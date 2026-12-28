// testdata package holds example functions.
package testdata

import (
	"bytes"
	"testing"
	"time"

	"golang.org/x/mod/modfile"
	"golang.org/x/tools/imports"

	"github.com/cweill/gotests/internal/models"
)

var (
	_ = modfile.Parse
	_ = imports.Process
	_ models.Path
)

func TestBar202(t *testing.T) {}

func TestFoo202(t *testing.T) {
	type args struct {
		d time.Duration
	}
	tests := []struct {
		name    string
		args    args
		wantW   string
		wantErr bool
	}{
		// TODO: Add test cases.
	}
	for _, tt := range tests {
		w := &bytes.Buffer{}
		if err := Foo202(w, tt.args.d); (err != nil) != tt.wantErr {
			t.Errorf("%q. Foo202() error = %v, wantErr %v", tt.name, err, tt.wantErr)
			continue
		}
		if tt.wantErr {
			continue
		}
		if gotW := w.String(); gotW != tt.wantW {
			t.Errorf("%q. Foo202() = %v, want %v", tt.name, gotW, tt.wantW)
		}
	}
}
