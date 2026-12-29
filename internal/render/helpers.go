package render

import (
	"fmt"
	"reflect"
	"regexp"
	"strings"

	"github.com/cweill/gotests/internal/models"
)

func fieldName(f *models.Field) string {
	var n string
	if f.IsNamed() {
		n = f.Name
	} else {
		n = f.Type.String()
	}
	return n
}

func receiverName(f *models.Receiver) string {
	var n string
	if f.IsNamed() {
		n = f.Name
	} else {
		n = f.ShortName()
	}
	if n == "name" {
		// Avoid conflict with test struct's "name" field.
		n = "n"
	} else if n == "t" {
		// Avoid conflict with test argument.
		// "tr" is short for t receiver.
		n = "tr"
	}
	return n
}

func parameterName(f *models.Field) string {
	var n string
	if f.IsNamed() {
		n = f.Name
	} else {
		n = fmt.Sprintf("in%v", f.Index)
	}
	return n
}

func wantName(f *models.Field) string {
	var n string
	if f.IsNamed() {
		n = "want" + strings.Title(f.Name)
	} else if f.Index == 0 {
		n = "want"
	} else {
		n = fmt.Sprintf("want%v", f.Index)
	}
	return n
}

func gotName(f *models.Field) string {
	var n string
	if f.IsNamed() {
		n = "got" + strings.Title(f.Name)
	} else if f.Index == 0 {
		n = "got"
	} else {
		n = fmt.Sprintf("got%v", f.Index)
	}
	return n
}

// typeArguments generates concrete type arguments for generic functions.
// Maps type parameter constraints to sensible concrete types for testing.
// Accepts interface{} to work with the template wrapper struct.
func typeArguments(data interface{}) string {
	var typeParams []*models.TypeParam
	var isGeneric, hasGenericReceiver bool

	// Use reflection to extract fields from the wrapper struct
	v := reflect.ValueOf(data)
	if v.Kind() == reflect.Ptr {
		v = v.Elem()
	}

	if v.Kind() == reflect.Struct {
		// Look for TypeParams field
		if tpField := v.FieldByName("TypeParams"); tpField.IsValid() {
			if tps, ok := tpField.Interface().([]*models.TypeParam); ok {
				typeParams = tps
				isGeneric = len(typeParams) > 0
			}
		}

		// Look for Receiver field to check if it's a generic receiver
		if recvField := v.FieldByName("Receiver"); recvField.IsValid() && !recvField.IsNil() {
			if recv, ok := recvField.Interface().(*models.Receiver); ok && recv != nil {
				hasGenericReceiver = recv.Type != nil && strings.Contains(recv.Type.Value, "[")
			}
		}
	}

	if !isGeneric && !hasGenericReceiver {
		return ""
	}

	// For generic receivers, we don't add type args to the method call
	// The receiver already has them
	if hasGenericReceiver {
		return ""
	}

	var args []string
	for _, tp := range typeParams {
		args = append(args, substituteTypeParams(tp.Name, typeParams))
	}

	if len(args) == 0 {
		return ""
	}

	return "[" + strings.Join(args, ", ") + "]"
}

// mapConstraintToType maps a type constraint to a concrete type for testing.
// Uses intelligent defaults based on the constraint type.
func mapConstraintToType(constraint string) string {
	constraint = strings.TrimSpace(constraint)
	// interface{ *T } is the same constraint as *T.
	if elem, ok := strings.CutPrefix(constraint, "interface{"); ok && !strings.Contains(elem, ";") {
		constraint = strings.TrimSpace(strings.TrimSuffix(elem, "}"))
	}

	switch {
	case constraint == "any":
		// For 'any', use int as a simple value type
		return "int"
	case constraint == "comparable":
		// For 'comparable', use string as it's commonly comparable
		return "string"
	case strings.Contains(constraint, "|"):
		// Union type - pick the first option, e.g. int for ~int | ~string
		parts := strings.Split(constraint, "|")
		firstType := strings.TrimSpace(strings.TrimPrefix(parts[0], "~"))
		// If it's a basic type, use it directly
		if isBasicTypeName(firstType) {
			return firstType
		}
		return firstType
	case strings.Contains(constraint, "~"):
		// Approximation constraint like ~int or ~string
		// Extract the underlying type
		constraint = strings.TrimPrefix(constraint, "~")
		constraint = strings.TrimSpace(constraint)
		return constraint
	case strings.HasPrefix(constraint, "*"):
		// Pointer type like *T, whose element is replaced later
		return constraint
	case isNumericConstraintName(constraint):
		// Handle common numeric constraint interfaces
		return "int"
	case constraint == "error":
		return "error"
	default:
		// For interface constraints or unknown types, use string as safe default
		return "string"
	}
}

// isBasicTypeName checks if a type name is a Go basic type
func isBasicTypeName(typeName string) bool {
	basicTypes := []string{
		"bool", "string",
		"int", "int8", "int16", "int32", "int64",
		"uint", "uint8", "uint16", "uint32", "uint64", "uintptr",
		"byte", "rune", "float32", "float64",
		"complex64", "complex128",
	}
	for _, bt := range basicTypes {
		if typeName == bt {
			return true
		}
	}
	return false
}

// isNumericConstraintName checks for common numeric constraint interfaces
func isNumericConstraintName(name string) bool {
	numericConstraints := []string{
		"Integer", "Signed", "Unsigned", "Float", "Complex", "Ordered",
		"constraints.Integer", "constraints.Signed", "constraints.Unsigned",
		"constraints.Float", "constraints.Complex", "constraints.Ordered",
	}
	for _, nc := range numericConstraints {
		if name == nc || strings.HasSuffix(name, "."+nc) {
			return true
		}
	}
	return false
}

// identifier matches a Go identifier.
var identifier = regexp.MustCompile(`[\pL_][\pL\p{Nd}_]*`)

// substituteTypeParams replaces each type parameter in typeStr with a concrete type.
// Only whole identifiers are replaced, so T does not change time.Time or pkg.T.
func substituteTypeParams(typeStr string, tps []*models.TypeParam) string {
	mapping := make(map[string]string, len(tps))
	for _, tp := range tps {
		mapping[tp.Name] = mapConstraintToType(tp.Constraint)
	}
	return replaceTypeParams(typeStr, mapping, make(map[string]bool))
}

// replaceTypeParams replaces the type parameters in typeStr, and those in the concrete types
// too: for [S ~[]E, E any], S becomes []int. A parameter in active is being replaced already
// and is left as it is, so constraints that refer to each other come to an end.
func replaceTypeParams(typeStr string, mapping map[string]string, active map[string]bool) string {
	var b strings.Builder
	end := 0
	for _, loc := range identifier.FindAllStringIndex(typeStr, -1) {
		before, name := typeStr[:loc[0]], typeStr[loc[0]:loc[1]]
		concreteType, ok := mapping[name]
		// The name after a selector dot belongs to another package. A variadic ... is not a selector.
		if !ok || active[name] || (strings.HasSuffix(before, ".") && !strings.HasSuffix(before, "...")) {
			continue
		}
		active[name] = true
		b.WriteString(typeStr[end:loc[0]])
		b.WriteString(replaceTypeParams(concreteType, mapping, active))
		active[name] = false
		end = loc[1]
	}
	b.WriteString(typeStr[end:])
	return b.String()
}

// fieldType returns the type of a field, substituting type parameters for generic functions
// This should be called from templates as: {{FieldType $ .}}
// where $ is the full template data context and . is the Field
func fieldType(data interface{}, field *models.Field) string {
	if field == nil || field.Type == nil {
		return ""
	}

	typeStr := field.Type.String()

	// Use reflection to get TypeParams from the wrapper struct
	v := reflect.ValueOf(data)
	if v.Kind() == reflect.Ptr {
		v = v.Elem()
	}

	if v.Kind() == reflect.Struct {
		// Get TypeParams to build mapping
		if tpField := v.FieldByName("TypeParams"); tpField.IsValid() {
			if tps, ok := tpField.Interface().([]*models.TypeParam); ok && len(tps) > 0 {
				typeStr = substituteTypeParams(typeStr, tps)
			}
		}
	}

	return typeStr
}

// receiverType returns the type of a receiver value (not pointer), substituting type parameters
// For generic receivers like *Set[T], this returns Set[string] (concrete instantiation).
// When rendering an external _test package, the type is qualified with the package name.
func receiverType(data interface{}, receiver *models.Receiver) string {
	if receiver == nil || receiver.Type == nil {
		return ""
	}

	typeStr := receiver.Type.Value // Use .Value not .String() to avoid the * prefix

	// Use reflection to get TypeParams from the wrapper struct
	v := reflect.ValueOf(data)
	if v.Kind() == reflect.Ptr {
		v = v.Elem()
	}

	if v.Kind() == reflect.Struct {
		// Get TypeParams to build mapping (but use receiver's type params, not function's)
		// For methods on generic types, we need to substitute based on the receiver's type params
		// The receiver type like Set[T] has its own type parameters
		// We'll use a simple heuristic: substitute common type param names

		// Extract type params from receiver type if it's generic (contains [...])
		if strings.Contains(typeStr, "[") {
			// For simplicity, get function's TypeParams and use them
			// This works because method type params shadow the receiver's type params
			if tpField := v.FieldByName("TypeParams"); tpField.IsValid() {
				if tps, ok := tpField.Interface().([]*models.TypeParam); ok && len(tps) > 0 {
					typeStr = substituteTypeParams(typeStr, tps)
				}
			}
		}

		// Tests in an external _test package must qualify the receiver type.
		if pt := v.FieldByName("PackageTest"); pt.IsValid() && pt.Kind() == reflect.Bool && pt.Bool() {
			if pn := v.FieldByName("PackageName"); pn.IsValid() && pn.Kind() == reflect.String && pn.String() != "" {
				typeStr = pn.String() + "." + typeStr
			}
		}
	}

	return typeStr
}
