// Package code fingerprints files and Go functions so a later change can be noticed.
package code

import (
	"crypto/sha256"
	"encoding/hex"
	"go/ast"
	"go/parser"
	"go/scanner"
	"go/token"
	"path/filepath"
	"strings"
)

// Function is one Go function with the names it calls directly in its own package.
type Function struct {
	Code  string
	Calls []string
}

// Fingerprint hashes source, ignoring comments and formatting if file is a Go file.
func Fingerprint(file, source string) string {
	if isGo(file) {
		source = tokens(source)
	}
	sum := sha256.Sum256([]byte(source))
	return hex.EncodeToString(sum[:])
}

// Functions returns the functions in a Go file by name, with methods as Type.Name, or nothing if it doesn't parse.
func Functions(file, source string) map[string]Function {
	if !isGo(file) {
		return nil
	}
	files := token.NewFileSet()
	parsed, err := parser.ParseFile(files, "", source, parser.SkipObjectResolution)
	if err != nil {
		return nil
	}
	positions := files.File(parsed.FileStart)
	found := map[string]Function{}
	for _, decl := range parsed.Decls {
		if fn, ok := decl.(*ast.FuncDecl); ok {
			name := functionName(fn)
			same := found[name]
			same.Code += source[positions.Offset(fn.Pos()):positions.Offset(fn.End())] + "\n"
			same.Calls = append(same.Calls, calls(fn)...)
			found[name] = same
		}
	}
	return found
}

func isGo(file string) bool { return filepath.Ext(file) == ".go" }

func tokens(source string) string {
	files := token.NewFileSet()
	var scan scanner.Scanner
	scan.Init(files.AddFile("", -1, len(source)), []byte(source), func(token.Position, string) {}, 0)
	var out strings.Builder
	separator := ""
	for {
		_, tok, text := scan.Scan()
		switch tok {
		case token.EOF:
			return out.String()
		case token.SEMICOLON, token.COMMA:
			separator = tok.String() + "\x00"
			continue
		case token.RBRACE, token.RPAREN:
			separator = ""
		}
		out.WriteString(separator + tok.String() + "\x00" + text + "\x00")
		separator = ""
	}
}

func functionName(fn *ast.FuncDecl) string {
	if receiver := receiverType(fn); receiver != "" {
		return receiver + "." + fn.Name.Name
	}
	return fn.Name.Name
}

func receiverType(fn *ast.FuncDecl) string {
	if fn.Recv == nil || len(fn.Recv.List) == 0 {
		return ""
	}
	expr := fn.Recv.List[0].Type
	for {
		switch e := expr.(type) {
		case *ast.StarExpr:
			expr = e.X
		case *ast.ParenExpr:
			expr = e.X
		case *ast.IndexExpr:
			expr = e.X
		case *ast.IndexListExpr:
			expr = e.X
		case *ast.Ident:
			return e.Name
		default:
			return ""
		}
	}
}

func calls(fn *ast.FuncDecl) []string {
	receiver := ""
	if fn.Recv != nil && len(fn.Recv.List) == 1 && len(fn.Recv.List[0].Names) == 1 {
		receiver = fn.Recv.List[0].Names[0].Name
	}
	var names []string
	ast.Inspect(fn, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		switch called := call.Fun.(type) {
		case *ast.Ident:
			names = append(names, called.Name)
		case *ast.SelectorExpr:
			if on, ok := called.X.(*ast.Ident); ok && receiver != "" && on.Name == receiver {
				names = append(names, receiverType(fn)+"."+called.Sel.Name)
			}
		}
		return true
	})
	return names
}
