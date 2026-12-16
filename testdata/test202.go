// testdata package holds example functions.
package testdata

import (
	"io"
	"time"
)

// Foo202 writes how long d is to w.
func Foo202(w io.Writer, d time.Duration) error {
	_, err := io.WriteString(w, d.String())
	return err
}
