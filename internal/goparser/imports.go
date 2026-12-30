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
	receivers := make(map[string]bool)
	for _, fn := range funcs {
		if fn.Receiver != nil {
			receivers[extractBaseTypeName(fn.Receiver.Type.Value)] = true
		}
	}
	imps := usedImports(f, signatures)
	for _, v := range fs {
		imps = AddImports(imps, usedImports(v, typeSpecs(v, receivers)))
	}
	for _, v := range append([]*ast.File{f}, fs...) {
		imps = AddImports(imps, parseImports(v.Imports))
	}
	return imps
}

// typeSpecs returns the declarations in f of the types with the given names.
func typeSpecs(f *ast.File, names map[string]bool) []ast.Node {
	var specs []ast.Node
	for _, d := range f.Decls {
		genDecl, ok := d.(*ast.GenDecl)
		if !ok {
			continue
		}
		for _, s := range genDecl.Specs {
			if spec, ok := s.(*ast.TypeSpec); ok && names[spec.Name.Name] {
				specs = append(specs, spec)
			}
		}
	}
	return specs
}

// usedImports returns the imports of f that the given nodes refer to.
func usedImports(f *ast.File, nodes []ast.Node) []*models.Import {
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
	var imps []*models.Import
	for _, imp := range parseImports(f.Imports) {
		if used[importName(imp)] {
			imps = append(imps, imp)
		}
	}
	return imps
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

// importName returns the name imp goes by in its file. Without an explicit name
// it is the one goimports assumes for the path, like yaml for gopkg.in/yaml.v3.
// Blank and dot imports don't take up a name, so the path is part of theirs.
func importName(imp *models.Import) string {
	switch imp.Name {
	case "":
	case "_", ".":
		return imp.Name + imp.Path
	default:
		return imp.Name
	}
	p, err := strconv.Unquote(imp.Path)
	if err != nil {
		return imp.Path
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
