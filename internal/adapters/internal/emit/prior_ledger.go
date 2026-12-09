package emit

// PriorLedger reads the merged claims and whole-file sums from the last sync.
type PriorLedger interface {
	MergedKeys(path string) []MergedKey
	MergedCreated(path string) bool
	MergedRecorded(path string) bool
	OutputSum(path string) string
}

// PriorLedgerFuncs implements PriorLedger with optional readers. A nil reader gives no record.
type PriorLedgerFuncs struct {
	Keys              func(string) []MergedKey
	Created, Recorded func(string) bool
	Sum               func(string) string
}

func (f PriorLedgerFuncs) MergedKeys(path string) []MergedKey {
	if f.Keys == nil {
		return nil
	}
	return f.Keys(path)
}

func (f PriorLedgerFuncs) MergedCreated(path string) bool {
	return f.Created != nil && f.Created(path)
}

func (f PriorLedgerFuncs) MergedRecorded(path string) bool {
	return f.Recorded != nil && f.Recorded(path)
}

func (f PriorLedgerFuncs) OutputSum(path string) string {
	if f.Sum == nil {
		return ""
	}
	return f.Sum(path)
}

// SetPriorLedger provides the ledger for this session. A nil ledger gives no record.
func (s *Session) SetPriorLedger(ledger PriorLedger) {
	if ledger == nil {
		s.ledger.Store(nil)
		return
	}
	s.ledger.Store(&ledger)
}

func (s *Session) prior() PriorLedger {
	if ledger := s.ledger.Load(); ledger != nil {
		return *ledger
	}
	return PriorLedgerFuncs{}
}
