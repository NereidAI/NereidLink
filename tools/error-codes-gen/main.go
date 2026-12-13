// Copyright (C) 2026 YIQISOFT
// SPDX-License-Identifier: Apache-2.0

// Command error-codes-gen regenerates the northbound error-code catalog
// at docs/protocols/northbound/error-codes.md from the gatewayapi handler
// sources. Error codes have no central enum: they are string literals at
// writeRESTError/writeOAuthError/sendError call sites, so a hand-written
// catalog would drift silently. The generator parses the package with
// go/ast (no type checking, no build constraints needed), resolves
// package-level string constants and net/http status constants, and
// renders a deterministic Markdown table. With -check it renders to a
// buffer and fails when the committed catalog is stale.
package main

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

const (
	gatewayDir = "internal/gatewayapi"
	outputPath = "docs/protocols/northbound/error-codes.md"
)

// entry aggregates every emission site of one error code.
type entry struct {
	code    string
	kinds   map[string]bool // "REST", "OAuth", "WebSocket"
	status  map[string]bool // resolved HTTP statuses, "frame" for WS-only
	sources map[string]bool // handler file basenames
}

func main() {
	check := len(os.Args) > 1 && os.Args[1] == "-check"

	httpStatus, err := loadHTTPStatuses()
	if err != nil {
		fatal("load net/http status constants: %v", err)
	}

	fset := token.NewFileSet()
	files, err := parsePackageFiles(fset, gatewayDir)
	if err != nil {
		fatal("parse %s: %v", gatewayDir, err)
	}

	consts := collectStringConsts(files)
	entries := map[string]*entry{}

	for _, file := range files {
		source := filepath.Base(fset.Position(file.Package).Filename)
		ast.Inspect(file, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			name := funcName(call.Fun)
			switch name {
			case "writeRESTError":
				// (w, status, code, message)
				if len(call.Args) >= 3 {
					record(entries, resolveCode(call.Args[2], consts), "REST",
						resolveStatus(call.Args[1], httpStatus), source)
				}
			case "writeOAuthError":
				// (w, code, message, status)
				if len(call.Args) >= 4 {
					record(entries, resolveCode(call.Args[1], consts), "OAuth",
						resolveStatus(call.Args[3], httpStatus), source)
				}
			case "sendError":
				// WebSocket frame: (code, message)
				if len(call.Args) >= 1 {
					record(entries, resolveCode(call.Args[0], consts), "WebSocket",
						"WS frame", source)
				}
			}
			return true
		})
	}

	rendered := render(entries)

	if check {
		committed, err := os.ReadFile(outputPath)
		if err != nil {
			fatal("read %s: %v (run `make northbound-error-codes`)", outputPath, err)
		}
		if !bytes.Equal(committed, []byte(rendered)) {
			fatal("%s is stale; run `make northbound-error-codes`", outputPath)
		}
		return
	}

	if err := os.WriteFile(outputPath, []byte(rendered), 0o600); err != nil {
		fatal("write %s: %v", outputPath, err)
	}
}

// parsePackageFiles parses every non-test .go file in dir individually.
// parser.ParseDir is deprecated (it ignores build-tag association) and
// drags in the deprecated ast.Package type; per-file ParseFile has
// neither issue and this generator needs syntax only, no type checking.
func parsePackageFiles(fset *token.FileSet, dir string) ([]*ast.File, error) {
	matches, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil {
		return nil, err
	}
	files := make([]*ast.File, 0, len(matches))
	for _, path := range matches {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		files = append(files, file)
	}
	return files, nil
}

// loadHTTPStatuses parses the standard library's status.go and maps
// identifier (e.g. StatusNotFound) to its numeric code ("404"). The GOROOT
// comes from `go env GOROOT`: runtime.GOROOT is deprecated and reports a
// meaningless path once the built binary is copied off the build machine.
func loadHTTPStatuses() (map[string]string, error) {
	out, err := exec.Command("go", "env", "GOROOT").Output()
	if err != nil {
		return nil, fmt.Errorf("go env GOROOT: %w", err)
	}
	path := filepath.Join(strings.TrimSpace(string(out)), "src", "net", "http", "status.go")
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	result := map[string]string{}
	for _, decl := range file.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.CONST {
			continue
		}
		for _, spec := range gen.Specs {
			vs, ok := spec.(*ast.ValueSpec)
			if !ok || len(vs.Names) != 1 || len(vs.Values) != 1 {
				continue
			}
			lit, ok := vs.Values[0].(*ast.BasicLit)
			if !ok || lit.Kind != token.INT {
				continue
			}
			result[vs.Names[0].Name] = lit.Value
		}
	}
	return result, nil
}

// collectStringConsts maps package-level string constant identifiers to
// literal values, resolving constant-to-constant references iteratively.
func collectStringConsts(files []*ast.File) map[string]string {
	raw := map[string]string{}
	for _, file := range files {
		for _, decl := range file.Decls {
			gen, ok := decl.(*ast.GenDecl)
			if !ok || gen.Tok != token.CONST {
				continue
			}
			for _, spec := range gen.Specs {
				vs, ok := spec.(*ast.ValueSpec)
				if !ok {
					continue
				}
				for i, name := range vs.Names {
					if i >= len(vs.Values) {
						continue
					}
					switch v := vs.Values[i].(type) {
					case *ast.BasicLit:
						if v.Kind == token.STRING {
							if s, err := strconv.Unquote(v.Value); err == nil {
								raw[name.Name] = s
							}
						}
					case *ast.Ident:
						raw[name.Name] = "@ref:" + v.Name
					}
				}
			}
		}
	}
	// Resolve references; const chains are short, bounded iterations
	// converge regardless of order.
	for range len(raw) + 1 {
		changed := false
		for k, v := range raw {
			if strings.HasPrefix(v, "@ref:") {
				target := strings.TrimPrefix(v, "@ref:")
				if resolved, ok := raw[target]; ok && !strings.HasPrefix(resolved, "@ref:") {
					raw[k] = resolved
					changed = true
				}
			}
		}
		if !changed {
			break
		}
	}
	return raw
}

func funcName(fun ast.Expr) string {
	switch v := fun.(type) {
	case *ast.Ident:
		return v.Name
	case *ast.SelectorExpr:
		return v.Sel.Name
	}
	return ""
}

// resolveCode turns a code expression into its literal string value.
func resolveCode(e ast.Expr, consts map[string]string) string {
	switch v := e.(type) {
	case *ast.BasicLit:
		if s, err := strconv.Unquote(v.Value); err == nil {
			return s
		}
	case *ast.Ident:
		if s, ok := consts[v.Name]; ok && !strings.HasPrefix(s, "@ref:") {
			return s
		}
		return v.Name
	}
	return exprText(e)
}

// resolveStatus turns an HTTP status expression into "404"-style text.
func resolveStatus(e ast.Expr, httpStatus map[string]string) string {
	switch v := e.(type) {
	case *ast.BasicLit:
		if v.Kind == token.INT {
			return v.Value
		}
	case *ast.SelectorExpr:
		if id, ok := v.X.(*ast.Ident); ok && id.Name == "http" {
			if code, ok := httpStatus[v.Sel.Name]; ok {
				return code
			}
		}
	}
	return exprText(e)
}

func exprText(e ast.Expr) string {
	var b strings.Builder
	fset := token.NewFileSet()
	if err := printer.Fprint(&b, fset, e); err != nil {
		return "<expr>"
	}
	return b.String()
}

func record(entries map[string]*entry, code, kind, status, source string) {
	if code == "" || strings.HasPrefix(code, "@ref:") {
		return
	}
	e := entries[code]
	if e == nil {
		e = &entry{
			code:    code,
			kinds:   map[string]bool{},
			status:  map[string]bool{},
			sources: map[string]bool{},
		}
		entries[code] = e
	}
	e.kinds[kind] = true
	e.status[status] = true
	e.sources[source] = true
}

// render produces the committed Markdown catalog.
func render(entries map[string]*entry) string {
	codes := make([]string, 0, len(entries))
	for code := range entries {
		codes = append(codes, code)
	}
	sort.Strings(codes)

	groups := map[string][]string{}
	for _, code := range codes {
		prefix := groupOf(code)
		groups[prefix] = append(groups[prefix], code)
	}
	groupNames := make([]string, 0, len(groups))
	for g := range groups {
		groupNames = append(groupNames, g)
	}
	sort.Strings(groupNames)

	var b strings.Builder
	b.WriteString("<!--\n")
	b.WriteString(" Copyright (C) 2026 YIQISOFT\n")
	b.WriteString(" SPDX-License-Identifier: Apache-2.0\n")
	b.WriteString("\n")
	b.WriteString(" This file is generated by tools/error-codes-gen from ")
	b.WriteString(gatewayDir)
	b.WriteString(". Do not edit by hand;\n run `make northbound-error-codes` after adding or changing an error code.\n")
	b.WriteString("-->\n\n")
	b.WriteString("# NereidLink northbound error-code catalog\n\n")
	fmt.Fprintf(&b, "Generated from every `writeRESTError`, `writeOAuthError` and WebSocket\n`sendError` call site in `%s`. One code may be emitted with more than\none HTTP status or from more than one handler; every observed value is\nlisted. The cross-cutting rules (envelope shape, branching guidance,\nWebSocket vocabulary) are in `integration-spec.md` §3; per-operation\nresponses are documented in `docs/api/openapi.yaml`.\n\n", gatewayDir)

	rest, oauth, ws := 0, 0, 0
	for _, e := range entries {
		if e.kinds["REST"] {
			rest++
		}
		if e.kinds["OAuth"] {
			oauth++
		}
		if e.kinds["WebSocket"] {
			ws++
		}
	}
	fmt.Fprintf(&b, "Summary: %d distinct codes (%d REST, %d OAuth, %d WebSocket).\n\n",
		len(entries), rest, oauth, ws)

	for _, group := range groupNames {
		title := group
		if group == "" {
			title = "Generic (unprefixed)"
		}
		b.WriteString("## " + title + "\n\n")
		b.WriteString("| Code | HTTP status | Transport | Source files |\n")
		b.WriteString("|---|---|---|---|\n")
		for _, code := range groups[group] {
			e := entries[code]
			b.WriteString("| `")
			b.WriteString(code)
			b.WriteString("` | ")
			b.WriteString(joinSorted(e.status))
			b.WriteString(" | ")
			b.WriteString(joinSorted(e.kinds))
			b.WriteString(" | ")
			b.WriteString(joinSorted(e.sources))
			b.WriteString(" |\n")
		}
		b.WriteString("\n")
	}
	return b.String()
}

// groupOf returns the domain prefix before the first underscore; OAuth's
// lowercase snake codes (invalid_client) keep their first segment too.
func groupOf(code string) string {
	if i := strings.Index(code, "_"); i > 0 {
		return code[:i]
	}
	return ""
}

func joinSorted(set map[string]bool) string {
	values := make([]string, 0, len(set))
	for v := range set {
		values = append(values, v)
	}
	sort.Strings(values)
	return strings.Join(values, ", ")
}

func fatal(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "error-codes-gen: "+format+"\n", args...)
	os.Exit(1)
}
