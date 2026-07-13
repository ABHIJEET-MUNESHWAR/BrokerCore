package domain

// RestoreFromSnapshot reconstructs an Order aggregate from a previously-taken
// Snapshot. It is used by persistence adapters to rehydrate stored state and by
// the in-memory store to make defensive copies. Because a Snapshot is only ever
// produced by a valid aggregate, restoration bypasses intake validation and
// trusts the persisted invariants.
func RestoreFromSnapshot(s Snapshot) *Order {
	o := &Order{
		id:          s.ID,
		clientID:    s.ClientID,
		account:     s.Account,
		symbol:      s.Symbol,
		side:        s.Side,
		orderType:   s.Type,
		tif:         s.TIF,
		quantity:    s.Quantity,
		limitPrice:  s.LimitPrice,
		filledQty:   s.FilledQty,
		state:       s.State,
		venue:       s.Venue,
		version:     s.Version,
		rejectCode:  s.RejectCode,
		createdAt:   s.CreatedAt,
		updatedAt:   s.UpdatedAt,
		avgPriceNum: Money{currency: s.AvgFillPrice.currency},
	}
	// Rebuild the VWAP numerator (avg * filledQty) so continued fills keep an
	// exact running average.
	if s.FilledQty > 0 {
		o.avgPriceNum = Money{
			currency: s.AvgFillPrice.currency,
			minor:    s.AvgFillPrice.minor * s.FilledQty,
		}
	}
	return o
}
