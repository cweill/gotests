package goparser

import (
	"go/ast"
	"path"
	"strconv"
	"strings"
	"unicode"

	"github.com/cweill/gotests/internal/models"
)

// collectImports returns the imports of f and of the other files of its package,
// fs, since the fields of a receiver may be declared there. Two files can use one
// name for different packages, such as rand for crypto/rand and math/rand, but the
// generated file can import only one of them. The ones its types need come first.
func collectImports(f *ast.File, fs []*ast.File, funcs []*models.Function) []*models.Import {
	var signatures []ast.Node
	for _, d := range f.Decls {
		if fDecl, ok := d.(*ast.FuncDecl); ok {
			signatures = append(signatures, fDecl.Type)
		}
	}
	imps := usedImports(f, signatures...)
	decls := typeDecls(fs)
	for _, fn := range funcs {
		if fn.Receiver == nil {
			continue
		}
		name := extractBaseTypeName(fn.Receiver.Type.Value)
		// The fields may come from another type of the package, as in type T Base.
		for d, ok := decls[name]; ok; d, ok = decls[name] {
			imps = AddImports(imps, usedImports(d.file, d.spec))
			delete(decls, name)
			if base, ok := d.spec.Type.(*ast.Ident); ok {
				name = base.Name
			}
		}
	}
	for _, v := range append([]*ast.File{f}, fs...) {
		imps = AddImports(imps, parseImports(v))
	}
	return imps
}

type typeDecl struct {
	file *ast.File
	spec *ast.TypeSpec
}

// typeDecls returns the package level types of fs by name.
func typeDecls(fs []*ast.File) map[string]typeDecl {
	decls := make(map[string]typeDecl)
	for _, f := range fs {
		for _, d := range f.Decls {
			genDecl, ok := d.(*ast.GenDecl)
			if !ok {
				continue
			}
			for _, s := range genDecl.Specs {
				if spec, ok := s.(*ast.TypeSpec); ok {
					decls[spec.Name.Name] = typeDecl{f, spec}
				}
			}
		}
	}
	return decls
}

// usedImports returns the imports of f that the given nodes refer to.
func usedImports(f *ast.File, nodes ...ast.Node) []*models.Import {
	used := usedNames(nodes...)
	var imps []*models.Import
	for _, imp := range parseImports(f) {
		if used[importName(imp)] {
			imps = append(imps, imp)
		}
	}
	return imps
}

// usedNames returns the names before a dot in the given nodes.
func usedNames(nodes ...ast.Node) map[string]bool {
	used := make(map[string]bool)
	for _, node := range nodes {
		ast.Inspect(node, func(n ast.Node) bool {
			if sel, ok := n.(*ast.SelectorExpr); ok {
				if pkg, ok := sel.X.(*ast.Ident); ok {
					used[pkg.Name] = true
				}
			}
			return true
		})
	}
	return used
}

// setPackageNames fills in the package names of the imports of f that have no
// explicit name. A path doesn't tell the name for certain, so the assumed one
// must occur in f and belong to one import only.
func setPackageNames(f *ast.File, imps []*models.Import) {
	used := usedNames(f)
	count := make(map[string]int)
	for _, imp := range imps {
		if imp.Name == "" {
			count[assumedName(imp.Path)]++
		} else {
			count[imp.Name]++
		}
	}
	for _, imp := range imps {
		if name := assumedName(imp.Path); imp.Name == "" && used[name] && count[name] == 1 {
			imp.PackageName = name
		}
	}
}

// AddImports appends the imports of another file to imps. It leaves out those
// whose name imps already uses, because a file cannot import a name twice.
func AddImports(imps, others []*models.Import) []*models.Import {
	names := make(map[string]bool, len(imps))
	for _, imp := range imps {
		names[importName(imp)] = true
	}
	for _, imp := range others {
		if !names[importName(imp)] {
			imps = append(imps, imp)
		}
	}
	return imps
}

// importName returns the name imp goes by in its file. Blank and dot imports, and
// those with an unknown name, are told apart by their path.
func importName(imp *models.Import) string {
	switch {
	case imp.Name == "_" || imp.Name == ".":
		return imp.Name + imp.Path
	case imp.Name != "":
		return imp.Name
	case imp.PackageName != "":
		return imp.PackageName
	}
	return imp.Path
}

// assumedName returns the package name that goimports assumes for a quoted import
// path, like yaml for "gopkg.in/yaml.v3".
func assumedName(quoted string) string {
	p, err := strconv.Unquote(quoted)
	if err != nil {
		return quoted
	}
	name := path.Base(p)
	if dir := path.Dir(p); dir != "." && name[0] == 'v' {
		if _, err := strconv.Atoi(name[1:]); err == nil {
			name = path.Base(dir)
		}
	}
	name = strings.TrimPrefix(name, "go-")
	if i := strings.IndexFunc(name, func(r rune) bool {
		return r != '_' && !unicode.IsLetter(r) && !unicode.IsDigit(r)
	}); i >= 0 {
		name = name[:i]
	}
	return name
}
