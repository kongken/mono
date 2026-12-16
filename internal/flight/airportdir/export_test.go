package airportdir

import "time"

// SetOpenTimeout and SetBeforeOpenHook let the external tests drive the file-type guards.
func SetOpenTimeout(d time.Duration) (restore func()) {
	old := openTimeout
	openTimeout = d
	return func() { openTimeout = old }
}

func SetBeforeOpenHook(f func(name string)) (restore func()) {
	testHookBeforeOpen.Store(&f)
	return func() { testHookBeforeOpen.Store(nil) }
}
