//go:build !unix

package airportdir

// openFlags has no non-blocking open on these platforms; the load timeout bounds the open instead.
const openFlags = 0
