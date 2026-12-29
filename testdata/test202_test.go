// testdata package holds example functions.
package testdata

import (
	"testing"

	"golang.org/x/mod/modfile" /* reads go.mod
	files */
	"golang.org/x/tools/imports"

	"github.com/cweill/gotests/internal/models"
)

var (
	_ = modfile.Parse
	_ = imports.Process
	_ models.Path
)

func TestBar202(t *testing.T) {}
