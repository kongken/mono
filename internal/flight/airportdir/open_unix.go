//go:build unix

package airportdir

import "syscall"

// openFlags keeps opening a file from blocking: a FIFO without a writer would otherwise hang the
// open call (and with it the service start). Regular files are unaffected.
const openFlags = syscall.O_NONBLOCK
