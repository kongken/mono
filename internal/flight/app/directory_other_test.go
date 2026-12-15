//go:build !unix

package app_test

import "testing"

func fifoVersion(t *testing.T) string { return "" }
