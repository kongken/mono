package airportdb

import "context"

// ExecForTest runs a statement through the reader's own pool, to prove that pool cannot write.
func ExecForTest(r *Reader, sql string) error {
	_, err := r.db.ExecContext(context.Background(), sql)
	return err
}
