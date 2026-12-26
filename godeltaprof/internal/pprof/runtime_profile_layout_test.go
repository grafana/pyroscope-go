package pprof

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"unsafe"
)

// TestRuntimeProfileRecordLayout verifies that the locally declared
// MemProfileRecord and BlockProfileRecord exactly match the layout of the
// record types that runtime.pprof_*ProfileInternal take in the active Go
// toolchain, and that the signatures of these functions are the expected ones.
// The runtime writes into our types via //go:linkname pprof_*ProfileInternal,
// so any drift in field count, name, type, order, offset or struct size
// silently corrupts the captured profile.
func TestRuntimeProfileRecordLayout(t *testing.T) {
	src := filepath.Join(goroot(t), "src")
	mprof := parseFile(t, filepath.Join(src, "runtime", "mprof.go"))
	profilerecord := parseFile(t, filepath.Join(src, "internal", "profilerecord", "profilerecord.go"))

	cases := []struct {
		fn        string
		signature string
		ours      reflect.Type
	}{
		{
			"pprof_memProfileInternal",
			"func(p []%s, inuseZero bool) (n int, ok bool)",
			reflect.TypeOf(MemProfileRecord{}),
		},
		{
			"pprof_blockProfileInternal",
			"func(p []%s) (n int, ok bool)",
			reflect.TypeOf(BlockProfileRecord{}),
		},
		{
			"pprof_mutexProfileInternal",
			"func(p []%s) (n int, ok bool)",
			reflect.TypeOf(BlockProfileRecord{}),
		},
	}
	for _, c := range cases {
		t.Run(c.fn, func(t *testing.T) {
			if c.fn == "pprof_memProfileInternal" && !memProfileViaLinkname {
				t.Skip("MemProfile uses the public runtime.MemProfile on this Go version")
			}
			fn := lookupFunc(t, mprof, c.fn)
			record := recordTypeName(t, fn)

			expected := fmt.Sprintf(c.signature, record)
			if actual := types.ExprString(fn.Type); actual != expected {
				t.Fatalf("%s: signature mismatch: runtime=%q ours=%q", c.fn, actual, expected)
			}

			file := mprof
			name, qualified := strings.CutPrefix(record, "profilerecord.")
			if qualified {
				file = profilerecord
			}
			compareLayout(t, record, lookupStruct(t, file, name), c.ours)
		})
	}
}

func goroot(t *testing.T) string {
	t.Helper()
	if root := os.Getenv("GOROOT"); root != "" {
		return root
	}
	stdout, err := exec.Command("go", "env", "GOROOT").Output()
	if err != nil {
		t.Fatalf("go env GOROOT: %v", err)
	}
	root := string(bytes.TrimSpace(stdout))
	if root == "" {
		t.Fatal("GOROOT not set; cannot locate runtime source")
	}

	return root
}

func parseFile(t *testing.T, src string) *ast.File {
	t.Helper()
	file, err := parser.ParseFile(token.NewFileSet(), src, nil, parser.SkipObjectResolution)
	if err != nil {
		t.Fatalf("parse %s: %v", src, err)
	}

	return file
}

func lookupFunc(t *testing.T, file *ast.File, name string) *ast.FuncDecl {
	t.Helper()
	for _, decl := range file.Decls {
		if fn, ok := decl.(*ast.FuncDecl); ok && fn.Recv == nil && fn.Name.Name == name {
			return fn
		}
	}
	t.Fatalf("func %s not found in package %s", name, file.Name.Name)

	return nil
}

// recordTypeName returns T for a function whose first parameter is a []T.
func recordTypeName(t *testing.T, fn *ast.FuncDecl) string {
	t.Helper()
	params := fn.Type.Params.List
	if len(params) == 0 {
		t.Fatalf("%s has no parameters", fn.Name.Name)
	}
	slice, ok := params[0].Type.(*ast.ArrayType)
	if !ok || slice.Len != nil {
		t.Fatalf("%s: first parameter is %s, want a slice", fn.Name.Name, types.ExprString(params[0].Type))
	}

	return types.ExprString(slice.Elt)
}

// lookupStruct type-checks only the declaration of the named struct, so that
// the rest of the file, such as the runtime's internal imports, is not needed.
func lookupStruct(t *testing.T, file *ast.File, name string) *types.Struct {
	t.Helper()
	decl := lookupTypeDecl(t, file, name)
	conf := &types.Config{}
	pkg, err := conf.Check(file.Name.Name, token.NewFileSet(),
		[]*ast.File{{Name: file.Name, Decls: []ast.Decl{decl}}}, nil)
	if err != nil {
		t.Fatalf("type-check %s: %v", name, err)
	}
	st, ok := pkg.Scope().Lookup(name).Type().Underlying().(*types.Struct)
	if !ok {
		t.Fatalf("%s is not a struct", name)
	}

	return st
}

func lookupTypeDecl(t *testing.T, file *ast.File, name string) *ast.GenDecl {
	t.Helper()
	for _, decl := range file.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok {
			continue
		}
		for _, spec := range gen.Specs {
			if ts, ok := spec.(*ast.TypeSpec); ok && ts.Name.Name == name {
				return gen
			}
		}
	}
	t.Fatalf("type %s not found in package %s", name, file.Name.Name)

	return nil
}

func compareLayout(t *testing.T, name string, theirs *types.Struct, ours reflect.Type) {
	t.Helper()
	if ours.Kind() != reflect.Struct {
		t.Fatalf("%s: ours is %s, want struct", name, ours.Kind())
	}

	if theirs.NumFields() != ours.NumField() {
		t.Fatalf("%s: field count mismatch: runtime=%d ours=%d",
			name, theirs.NumFields(), ours.NumField())
	}

	ptrSize := int64(unsafe.Sizeof(uintptr(0)))
	sizes := &types.StdSizes{WordSize: ptrSize, MaxAlign: ptrSize}

	theirFields := make([]*types.Var, theirs.NumFields())
	for i := range theirs.NumFields() {
		theirFields[i] = theirs.Field(i)
	}
	theirOffsets := sizes.Offsetsof(theirFields)

	for i := range theirs.NumFields() {
		their := theirs.Field(i)
		our := ours.Field(i)

		if their.Name() != our.Name {
			t.Errorf("%s field %d: name mismatch: runtime=%q ours=%q",
				name, i, their.Name(), our.Name)
		}

		theirType := their.Type().String()
		ourType := our.Type.String()
		if theirType != ourType {
			t.Errorf("%s field %q: type mismatch: runtime=%s ours=%s",
				name, their.Name(), theirType, ourType)
		}

		theirSize := sizes.Sizeof(their.Type())
		ourSize := int64(our.Type.Size())
		if theirSize != ourSize {
			t.Errorf("%s field %q: size mismatch: runtime=%d ours=%d",
				name, their.Name(), theirSize, ourSize)
		}

		theirOffset := theirOffsets[i]
		ourOffset := int64(our.Offset)
		if theirOffset != ourOffset {
			t.Errorf("%s field %q: offset mismatch: runtime=%d ours=%d",
				name, their.Name(), theirOffset, ourOffset)
		}
	}

	theirSize := sizes.Sizeof(theirs)
	ourSize := int64(ours.Size())
	if theirSize != ourSize {
		t.Errorf("%s: struct size mismatch: runtime=%d ours=%d", name, theirSize, ourSize)
	}
}
