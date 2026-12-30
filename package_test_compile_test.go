package gotests

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"sync"
	"testing"
)

// TestPackageTestOutputCompiles checks that tests generated for an external
// _test package build against the package under test, which golden files
// alone cannot show.
func TestPackageTestOutputCompiles(t *testing.T) {
	if testing.Short() {
		t.Skip("runs the go command")
	}
	goBin, err := exec.LookPath("go")
	if err != nil {
		t.Skip("go command not found")
	}
	const src = "testdata/packagetest/shapes/shapes.go"
	gts, err := GenerateTests(src, &Options{PackageTest: true, Subtests: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(gts) != 1 {
		t.Fatalf("GenerateTests(%s) returned %d tests, want 1", src, len(gts))
	}

	// Recreate the package at the import path the generated test expects:
	// github.com/cweill/gotests/testdata/packagetest/shapes.
	mod := t.TempDir()
	pkg := filepath.Join(mod, "shapes")
	b, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{
		filepath.Join(mod, "go.mod"):         []byte("module github.com/cweill/gotests/testdata/packagetest\n\ngo 1.24\n"),
		filepath.Join(pkg, "shapes.go"):      b,
		filepath.Join(pkg, "shapes_test.go"): gts[0].Output,
	}
	if err := os.Mkdir(pkg, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, data := range files {
		if err := os.WriteFile(name, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}

	cmd := exec.Command(goBin, "test", "-count=1", "-run", "^$", "./shapes")
	cmd.Dir = mod
	cmd.Env = append(os.Environ(), "GOWORK=off", "GOFLAGS=-mod=mod", "GOPROXY=off")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("generated _test package does not compile: %v\n%s\n--- shapes_test.go:\n%s", err, out, gts[0].Output)
	}
}

// TestSameImportNameOutputCompiles checks packages with files that use the same
// name for different imports, of which a generated test can have only one.
func TestSameImportNameOutputCompiles(t *testing.T) {
	if testing.Short() {
		t.Skip("runs the go command")
	}
	goBin, err := exec.LookPath("go")
	if err != nil {
		t.Skip("go command not found")
	}
	files := map[string]string{
		"go.mod": "module dice\n\ngo 1.24\n",
		"dice.go": `package dice

import "math/rand"

type Dice struct{ rnd *rand.Rand }

func New(src rand.Source) *Dice { return &Dice{rnd: rand.New(src)} }
`,
		// Uses crypto/rand only in a body, but the fields of Dice need math/rand.
		"token.go": `package dice

import "crypto/rand"

func Token() string { return rand.Text() }

func (d *Dice) Token() string { return rand.Text() }
`,
		"reader.go": `package dice

import (
	"bufio"
	crand "crypto/rand"
	"io"
)

func Reader() *bufio.Reader { return bufio.NewReader(io.LimitReader(crand.Reader, 8)) }
`,
		// The same package under an explicit name.
		"source.go": `package dice

import rand "math/rand"

func Source(r *rand.Rand) rand.Source { return r }
`,
		// The fields of Loaded are those of Dice.
		"loaded.go": `package dice

import "crypto/rand"

type Loaded Dice

func (l *Loaded) Key() string { return rand.Text() }
`,
		// An existing test file with the other rand.
		"seed.go": `package dice

import "crypto/rand"

func Seed() (b [8]byte) {
	rand.Read(b[:])
	return b
}
`,
		"seed_test.go": `package dice

import (
	"math/rand"
	"testing"
)

func TestShuffle(t *testing.T) { rand.Shuffle(0, nil) }
`,
	}
	for _, packageTest := range []bool{false, true} {
		t.Run(fmt.Sprintf("PackageTest=%v", packageTest), func(t *testing.T) {
			dir := t.TempDir()
			for name, src := range files {
				if packageTest && name == "seed_test.go" {
					continue // Tests of the package itself can't be extended with external ones.
				}
				if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			gts, err := GenerateTests(dir+"/", &Options{Subtests: true, PackageTest: packageTest})
			if err != nil {
				t.Fatal(err)
			}
			if got, want := len(gts), 6; got != want {
				t.Fatalf("GenerateTests() returned %d results, want %d", got, want)
			}
			for _, gt := range gts {
				if err := os.WriteFile(gt.Path, gt.Output, 0o644); err != nil {
					t.Fatal(err)
				}
			}

			cmd := exec.Command(goBin, "test", "-count=1", "-run", "^$", ".")
			cmd.Dir = dir
			cmd.Env = append(os.Environ(), "GOWORK=off", "GOFLAGS=-mod=mod", "GOPROXY=off")
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Errorf("generated tests do not compile: %v\n%s", err, out)
			}
		})
	}
}

// TestTypeParamConstraintOutputCompiles checks the types of generated tests
// when the constraint of a type parameter refers to another type parameter.
func TestTypeParamConstraintOutputCompiles(t *testing.T) {
	if testing.Short() {
		t.Skip("runs the go command")
	}
	goBin, err := exec.LookPath("go")
	if err != nil {
		t.Skip("go command not found")
	}
	const src = `package list

type List[S ~[]E, E any] struct{ s S }

func (l *List[S, E]) Set(s S, e E) bool { return true }

func First[S ~[]E, E any](s S) E { return s[0] }

func Keys[M ~map[K]V, K comparable, V any](m M) []K { return nil }
`
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module list\n\ngo 1.24\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "list.go"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	gts, err := GenerateTests(filepath.Join(dir, "list.go"), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(gts) != 1 {
		t.Fatalf("GenerateTests() returned %d results, want 1", len(gts))
	}
	if err := os.WriteFile(filepath.Join(dir, "list_test.go"), gts[0].Output, 0o644); err != nil {
		t.Fatal(err)
	}

	cmd := exec.Command(goBin, "test", "-count=1", "-run", "^$", ".")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOWORK=off", "GOFLAGS=-mod=mod", "GOPROXY=off")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("generated test does not compile: %v\n%s\n--- list_test.go:\n%s", err, out, gts[0].Output)
	}
}

// TestRenamedReceiverTypeParamOutputCompiles checks methods that give the type
// parameters of their receiver other names than the type declaration does.
func TestRenamedReceiverTypeParamOutputCompiles(t *testing.T) {
	if testing.Short() {
		t.Skip("runs the go command")
	}
	goBin, err := exec.LookPath("go")
	if err != nil {
		t.Skip("go command not found")
	}
	const src = `package node

type T struct{}

type Node[T any] struct{ v T }

func (n *Node[V]) Get() V { return n.v }

func (n Node[V]) With(v V, f func(...V) []V) *Node[V] { return &n }

func (n *Node[_]) Len() int { return 0 }

func (n *Node[_]) Tag(x T) T { return x }

type Pair[A comparable, B any] struct {
	a A
	b B
}

func (p *Pair[B, A]) Swapped(b B, a A) (B, A) { return b, a }

func (p *Pair[_, _]) Reset() bool { return true }

type List[S ~[]E, E any] struct{ s S }

func (l *List[X, Y]) Set(x X, y Y) bool { return true }

func (l *List[E, S]) Swapped(x E, y S) bool { return true }
`
	for _, packageTest := range []bool{false, true} {
		t.Run(fmt.Sprintf("PackageTest=%v", packageTest), func(t *testing.T) {
			dir := t.TempDir()
			write := func(name string, b []byte) {
				t.Helper()
				if err := os.WriteFile(filepath.Join(dir, name), b, 0o644); err != nil {
					t.Fatal(err)
				}
			}
			write("go.mod", []byte("module node\n\ngo 1.24\n"))
			write("node.go", []byte(src))
			gts, err := GenerateTests(filepath.Join(dir, "node.go"), &Options{Subtests: true, PackageTest: packageTest})
			if err != nil {
				t.Fatal(err)
			}
			if len(gts) != 1 {
				t.Fatalf("GenerateTests() returned %d results, want 1", len(gts))
			}
			if got, want := len(gts[0].Functions), 8; got != want {
				t.Errorf("generated %d tests, want %d", got, want)
			}
			write("node_test.go", gts[0].Output)

			cmd := exec.Command(goBin, "test", "-count=1", "-run", "^$", ".")
			cmd.Dir = dir
			cmd.Env = append(os.Environ(), "GOWORK=off", "GOFLAGS=-mod=mod", "GOPROXY=off")
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("generated test does not compile: %v\n%s\n--- node_test.go:\n%s", err, out, gts[0].Output)
			}
		})
	}
}

func TestPackageTestReportsSkipped(t *testing.T) {
	const src = "testdata/packagetest/shapes/shapes.go"
	var mu sync.Mutex
	var skipped []SkippedFunction
	onSkip := func(s SkippedFunction) {
		mu.Lock()
		defer mu.Unlock()
		skipped = append(skipped, s)
	}

	gts, err := GenerateTests(src, &Options{PackageTest: true, OnSkip: onSkip})
	if err != nil {
		t.Fatal(err)
	}
	if len(gts) != 1 {
		t.Fatalf("GenerateTests() returned %d tests, want 1", len(gts))
	}
	abs, err := filepath.Abs(src)
	if err != nil {
		t.Fatal(err)
	}
	want := []SkippedFunction{
		{Path: abs, Name: "Configure", Reason: "uses unexported type config"},
		{Path: abs, Name: "server.Start", Reason: "receiver type server is unexported"},
	}
	if !reflect.DeepEqual(skipped, want) {
		t.Errorf("skipped = %+v, want %+v", skipped, want)
	}

	// When every selected function is skipped, no result is returned, so
	// callers that write each result's Output never empty a test file.
	skipped = nil
	gts, err = GenerateTests(src, &Options{PackageTest: true, Only: regexp.MustCompile(`^Configure$`), OnSkip: onSkip})
	if err != nil {
		t.Fatal(err)
	}
	if len(gts) != 0 {
		t.Errorf("all functions skipped: GenerateTests() returned %d results, want 0", len(gts))
	}
	if len(skipped) != 1 {
		t.Errorf("all functions skipped: OnSkip called %d times, want 1", len(skipped))
	}
}
