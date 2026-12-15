package flightrelease

// HoldForTest runs fn while an operation is in progress.
func (o *Orchestrator) HoldForTest(fn func()) {
	unlock, err := o.lock()
	if err != nil {
		panic(err)
	}
	defer unlock()
	fn()
}
