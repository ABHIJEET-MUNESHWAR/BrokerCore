// Package store provides an in-memory OrderRepository. Orders are sharded across
// a fixed number of independently-locked partitions keyed by a hash of the order
// ID, which removes the single global-mutex bottleneck and models the horizontal
// partitioning strategy used by the production Postgres schema (see
// migrations/0001_init.sql, which range-partitions the orders table by date and
// hash-subpartitions by account).
//
// A second, independently-sharded index maps the caller idempotency key
// (account + client order id) to an order ID. Because this index is hashed by the
// idempotency key rather than the order ID, uniqueness is enforced globally even
// though two same-key orders would otherwise land in different order shards.
package store

import (
	"context"
	"hash/fnv"
	"sort"
	"sync"

	"github.com/ABHIJEET-MUNESHWAR/BrokerCore/internal/domain"
	"github.com/ABHIJEET-MUNESHWAR/BrokerCore/internal/ports"
)

// shard is one independently-locked partition of the order space.
type shard struct {
	mu   sync.RWMutex
	byID map[domain.OrderID]*orderRecord
}

// orderRecord stores the aggregate alongside its persisted version.
type orderRecord struct {
	order   *domain.Order
	version uint64
}

// clientKey is the composite idempotency key (account + client order id).
type clientKey struct {
	account  domain.AccountID
	clientID domain.ClientOrderID
}

// idxShard is one partition of the idempotency-key index.
type idxShard struct {
	mu sync.RWMutex
	m  map[clientKey]domain.OrderID
}

// ShardedOrderRepository is a concurrent, horizontally-partitioned order store.
type ShardedOrderRepository struct {
	shards []*shard
	idx    []*idxShard
	shardN uint32
}

// compile-time assertion that the adapter satisfies the port.
var _ ports.OrderRepository = (*ShardedOrderRepository)(nil)

// NewShardedOrderRepository creates a repository with shardCount partitions,
// rounded up to the next power of two so the shard index is a cheap bit-mask.
func NewShardedOrderRepository(shardCount int) *ShardedOrderRepository {
	n := nextPow2(shardCount)
	shards := make([]*shard, n)
	idx := make([]*idxShard, n)
	for i := range shards {
		shards[i] = &shard{byID: make(map[domain.OrderID]*orderRecord)}
		idx[i] = &idxShard{m: make(map[clientKey]domain.OrderID)}
	}
	return &ShardedOrderRepository{shards: shards, idx: idx, shardN: uint32(n)}
}

func hashStr(s string) uint32 {
	h := fnv.New32a()
	_, _ = h.Write([]byte(s))
	return h.Sum32()
}

// shardFor selects the order partition for an order ID.
func (r *ShardedOrderRepository) shardFor(id domain.OrderID) *shard {
	return r.shards[hashStr(string(id))&(r.shardN-1)]
}

// idxFor selects the idempotency-index partition for a client key.
func (r *ShardedOrderRepository) idxFor(ck clientKey) *idxShard {
	return r.idx[hashStr(string(ck.account)+"\x00"+string(ck.clientID))&(r.shardN-1)]
}

// Save inserts a new order, rejecting duplicate IDs and idempotency keys. The
// idempotency key is reserved (under its own index-shard lock) before the order
// is written, so concurrent same-key inserts cannot both succeed.
func (r *ShardedOrderRepository) Save(_ context.Context, o *domain.Order) error {
	hasClient := o.ClientID() != ""
	ck := clientKey{account: o.Account(), clientID: o.ClientID()}

	if hasClient {
		is := r.idxFor(ck)
		is.mu.Lock()
		defer is.mu.Unlock()
		if _, exists := is.m[ck]; exists {
			return ports.ErrDuplicate
		}
	}

	s := r.shardFor(o.ID())
	s.mu.Lock()
	if _, exists := s.byID[o.ID()]; exists {
		s.mu.Unlock()
		return ports.ErrDuplicate
	}
	s.byID[o.ID()] = &orderRecord{order: cloneOrder(o), version: o.Version()}
	s.mu.Unlock()

	if hasClient {
		r.idxFor(ck).m[ck] = o.ID() // index-shard lock still held via defer
	}
	return nil
}

// Update persists a mutated order under optimistic concurrency control.
func (r *ShardedOrderRepository) Update(_ context.Context, o *domain.Order, expectedVersion uint64) error {
	s := r.shardFor(o.ID())
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, ok := s.byID[o.ID()]
	if !ok {
		return ports.ErrNotFound
	}
	if rec.version != expectedVersion {
		return ports.ErrVersionConflict
	}
	s.byID[o.ID()] = &orderRecord{order: cloneOrder(o), version: o.Version()}
	return nil
}

// Get returns a defensive copy of the stored order.
func (r *ShardedOrderRepository) Get(_ context.Context, id domain.OrderID) (*domain.Order, error) {
	s := r.shardFor(id)
	s.mu.RLock()
	defer s.mu.RUnlock()
	rec, ok := s.byID[id]
	if !ok {
		return nil, ports.ErrNotFound
	}
	return cloneOrder(rec.order), nil
}

// FindByClientID resolves an idempotency key to its order via the index.
func (r *ShardedOrderRepository) FindByClientID(ctx context.Context, acct domain.AccountID, clientID domain.ClientOrderID) (*domain.Order, error) {
	if clientID == "" {
		return nil, ports.ErrNotFound
	}
	ck := clientKey{account: acct, clientID: clientID}
	is := r.idxFor(ck)
	is.mu.RLock()
	id, ok := is.m[ck]
	is.mu.RUnlock()
	if !ok {
		return nil, ports.ErrNotFound
	}
	return r.Get(ctx, id)
}

// ListByAccount returns a newest-first page of an account's orders. It scans all
// shards; production reads use the Postgres read-model index on (account, created).
func (r *ShardedOrderRepository) ListByAccount(_ context.Context, acct domain.AccountID, limit, offset int) ([]*domain.Order, error) {
	if limit <= 0 {
		limit = 50
	}
	var all []*domain.Order
	for _, s := range r.shards {
		s.mu.RLock()
		for _, rec := range s.byID {
			if rec.order.Account() == acct {
				all = append(all, cloneOrder(rec.order))
			}
		}
		s.mu.RUnlock()
	}
	sort.Slice(all, func(i, j int) bool {
		return all[i].CreatedAt().After(all[j].CreatedAt())
	})
	if offset >= len(all) {
		return []*domain.Order{}, nil
	}
	end := offset + limit
	if end > len(all) {
		end = len(all)
	}
	return all[offset:end], nil
}

// cloneOrder returns a deep-enough copy so callers cannot mutate stored state.
// The aggregate exposes only value-typed accessors, so reconstructing from its
// snapshot is a safe, allocation-light clone.
func cloneOrder(o *domain.Order) *domain.Order {
	return domain.RestoreFromSnapshot(o.Snapshot())
}

// nextPow2 rounds n up to the nearest power of two (minimum 1).
func nextPow2(n int) int {
	if n < 1 {
		return 1
	}
	p := 1
	for p < n {
		p <<= 1
	}
	return p
}
