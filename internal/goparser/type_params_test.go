package goparser

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/cweill/gotests/internal/models"
)

func TestParser_Parse_ReceiverTypeParams(t *testing.T) {
	tests := []struct {
		name         string
		typeDecl     string
		method       string
		wantReceiver string
		want         []models.TypeParam
	}{
		{
			name:         "same names",
			typeDecl:     "type M[K comparable, V any] struct{}",
			method:       "func (m *M[K, V]) F(k K) V",
			wantReceiver: "M[K, V]",
			want:         []models.TypeParam{{Name: "K", Constraint: "comparable"}, {Name: "V", Constraint: "any"}},
		},
		{
			name:         "other names",
			typeDecl:     "type M[K comparable, V any] struct{}",
			method:       "func (m M[A, B]) F(a A) B",
			wantReceiver: "M[A, B]",
			want:         []models.TypeParam{{Name: "A", Constraint: "comparable"}, {Name: "B", Constraint: "any"}},
		},
		{
			name:         "swapped names in a constraint",
			typeDecl:     "type L[S ~[]E, E any] struct{}",
			method:       "func (l *L[E, S]) F()",
			wantReceiver: "L[E, S]",
			want:         []models.TypeParam{{Name: "E", Constraint: "~[]S"}, {Name: "S", Constraint: "any"}},
		},
		{
			name:         "only types are renamed in a constraint",
			typeDecl:     "type L[T interface{ T(T) pkg.T }] struct{}",
			method:       "func (l *L[V]) F()",
			wantReceiver: "L[V]",
			want:         []models.TypeParam{{Name: "V", Constraint: "interface{T(V) pkg.T}"}},
		},
		{
			name:         "blank names",
			typeDecl:     "type M[K comparable, V any] struct{}",
			method:       "func (m *M[_, _]) F()",
			wantReceiver: "M[K, V]",
			want:         []models.TypeParam{{Name: "K", Constraint: "comparable"}, {Name: "V", Constraint: "any"}},
		},
		{
			name:         "blank name next to a parameter with its declared name",
			typeDecl:     "type M[K comparable, V any] struct{}",
			method:       "func (m *M[_, K]) F() K",
			wantReceiver: "M[K_, K]",
			want:         []models.TypeParam{{Name: "K_", Constraint: "comparable"}, {Name: "K", Constraint: "any"}},
		},
		{
			name:         "blank name and a package type with its declared name",
			typeDecl:     "type T struct{}\ntype N[T any] struct{}",
			method:       "func (n *N[_]) F(x T)",
			wantReceiver: "N[T_]",
			want:         []models.TypeParam{{Name: "T_", Constraint: "any"}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "a.go")
			src := "package a\n\n" + tt.typeDecl + "\n\n" + tt.method + " { panic(0) }\n"
			if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
				t.Fatal(err)
			}
			r, err := (&Parser{}).Parse(path, nil)
			if err != nil {
				t.Fatal(err)
			}
			fn := r.Funcs[0]
			if got := fn.Receiver.Type.Value; got != tt.wantReceiver {
				t.Errorf("receiver type = %q, want %q", got, tt.wantReceiver)
			}
			if len(fn.TypeParams) != len(tt.want) {
				t.Fatalf("got %d type parameters, want %d", len(fn.TypeParams), len(tt.want))
			}
			for i, want := range tt.want {
				if got := *fn.TypeParams[i]; got != want {
					t.Errorf("type parameter %d = %+v, want %+v", i, got, want)
				}
			}
		})
	}
}
