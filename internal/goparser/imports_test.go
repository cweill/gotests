package goparser

import (
	"go/parser"
	"go/token"
	"testing"
)

func TestAddImports(t *testing.T) {
	tests := []struct {
		name       string
		have, more string // the import and the code that uses it
		want       int
	}{
		{"different names", `import "fmt"; var _ = fmt.Sprint`, `import "io"; var _ = io.EOF`, 2},
		{"same import", `import "fmt"; var _ = fmt.Sprint`, `import "fmt"; var _ = fmt.Sprint`, 1},
		{"same last element", `import "text/template"; var _ = template.New`, `import "html/template"; var _ = template.New`, 1},
		{"renamed", `import "math/rand"; var _ = rand.Int`, `import crand "crypto/rand"; var _ = crand.Reader`, 2},
		{"renamed to a used name", `import "errors"; var _ = errors.New`, `import errors "github.com/pkg/errors"; var _ = errors.New`, 1},
		{"explicit package name", `import "time"; var _ = time.Now`, `import time "time"; var _ = time.Now`, 1},
		{"major version", `import "math/rand"; var _ = rand.Int`, `import "math/rand/v2"; var _ = rand.Int`, 1},
		{"gopkg.in version", `import "sigs.k8s.io/yaml"; var _ = yaml.Marshal`, `import "gopkg.in/yaml.v3"; var _ = yaml.Marshal`, 1},
		{"go- prefix", `import "example.com/redis"; var _ = redis.Nil`, `import "github.com/redis/go-redis/v9"; var _ = redis.Nil`, 1},
		{"name not in the path", `import "example.com/a/log"; var _ = log.New`, `import "example.com/b/log"; var _ = audit.New`, 2},
		{"blank", `import _ "image/png"`, `import _ "image/gif"`, 2},
		{"same blank", `import _ "embed"`, `import _ "embed"`, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fset := token.NewFileSet()
			have, err := parser.ParseFile(fset, "have.go", "package p; "+tt.have, 0)
			if err != nil {
				t.Fatal(err)
			}
			more, err := parser.ParseFile(fset, "more.go", "package p; "+tt.more, 0)
			if err != nil {
				t.Fatal(err)
			}
			imps := parseImports(have)
			first := *imps[0]
			got := AddImports(imps, parseImports(more))
			if len(got) != tt.want {
				t.Errorf("AddImports() returned %d imports, want %d", len(got), tt.want)
			}
			if *got[0] != first {
				t.Errorf("AddImports() put %v first, want %v", *got[0], first)
			}
		})
	}
}
