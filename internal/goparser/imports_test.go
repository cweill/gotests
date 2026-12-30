package goparser

import (
	"testing"

	"github.com/cweill/gotests/internal/models"
)

func TestAddImports(t *testing.T) {
	tests := []struct {
		name       string
		have, more models.Import
		want       int
	}{
		{"different names", models.Import{Path: `"fmt"`}, models.Import{Path: `"io"`}, 2},
		{"same import", models.Import{Path: `"fmt"`}, models.Import{Path: `"fmt"`}, 1},
		{"same last element", models.Import{Path: `"text/template"`}, models.Import{Path: `"html/template"`}, 1},
		{"renamed", models.Import{Path: `"math/rand"`}, models.Import{Name: "crand", Path: `"crypto/rand"`}, 2},
		{"renamed to a used name", models.Import{Path: `"errors"`}, models.Import{Name: "errors", Path: `"github.com/pkg/errors"`}, 1},
		{"explicit package name", models.Import{Path: `"time"`}, models.Import{Name: "time", Path: `"time"`}, 1},
		{"major version", models.Import{Path: `"math/rand"`}, models.Import{Path: `"math/rand/v2"`}, 1},
		{"gopkg.in version", models.Import{Path: `"sigs.k8s.io/yaml"`}, models.Import{Path: `"gopkg.in/yaml.v3"`}, 1},
		{"go- prefix", models.Import{Path: `"example.com/redis"`}, models.Import{Path: `"github.com/redis/go-redis/v9"`}, 1},
		{"blank", models.Import{Name: "_", Path: `"image/png"`}, models.Import{Name: "_", Path: `"image/gif"`}, 2},
		{"same blank", models.Import{Name: "_", Path: `"embed"`}, models.Import{Name: "_", Path: `"embed"`}, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := AddImports([]*models.Import{&tt.have}, []*models.Import{&tt.more})
			if len(got) != tt.want {
				t.Errorf("AddImports() returned %d imports, want %d", len(got), tt.want)
			}
			if *got[0] != tt.have {
				t.Errorf("AddImports() put %v first, want %v", *got[0], tt.have)
			}
		})
	}
}
