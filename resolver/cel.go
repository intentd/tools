package resolver

import (
	"fmt"
	"reflect"
	"sort"
	"strings"
	"sync"
	"text/template"

	"cel.dev/cel-go/cel"
	celast "cel.dev/cel-go/common/ast"
	"cel.dev/cel-go/interpreter"

	"github.com/intentd/kel"
	kelcel "github.com/intentd/kel/cel"
	"github.com/intentd/tools/structured"
)

// celConfig is a Resolver's CEL setup, shared by the Resolvers With derives
// from it, so an expression is compiled once for all of them.
type celConfig struct {
	opts []cel.EnvOption

	mu       sync.Mutex
	envs     map[string]*cel.Env    // by the sorted names of the variables
	programs map[string]cel.Program // by variables and expression
}

// WithCEL returns a Resolver whose CEL environment has opts added to KEL's
// functions (other libraries, extensions). r is unchanged. Every resolver
// evaluates CEL; this only extends it.
func (r *Resolver) WithCEL(opts ...cel.EnvOption) *Resolver {
	out := *r
	out.cel = newCELConfig(opts)
	return &out
}

func newCELConfig(opts []cel.EnvOption) *celConfig {
	return &celConfig{
		opts:     append([]cel.EnvOption(nil), opts...),
		envs:     map[string]*cel.Env{},
		programs: map[string]cel.Program{},
	}
}

// ObjectVariable names, in CEL, the data a template reads as ".": what KEL's
// functions take as their object, as in imagesOutsideRegistry(object, p).
const ObjectVariable = "object"

// Eval evaluates a bare CEL expression (no ${ }) against r's data and
// returns its value with its type: a bool, int64, float64, string, []any or
// map[string]any. CEL sees what a template sees: each top-level data key is a
// variable (a Resolver With("value", v) evaluates `string(value) + "s"`), the
// data itself is object (a template's "."), and each function a template
// calls without arguments that is not KEL's (a user function, a value) is a
// name, evaluated when it is read.
func (r *Resolver) Eval(expr string) (any, error) {
	if r.cel == nil {
		r.cel = newCELConfig(nil) // a Resolver built without New
	}
	prg, err := r.cel.program(expr, celVariables(r.data, r.funcs))
	if err != nil {
		return nil, err
	}
	out, _, err := prg.Eval(&activation{data: r.data, funcs: r.funcs})
	if err != nil {
		return nil, fmt.Errorf("evaluating %q: %w", expr, err)
	}
	return kelcel.Native(out), nil
}

// celVariables are the names CEL sees: data's keys, object, and the
// argument-less functions of funcs that are not KEL's, sorted.
func celVariables(data map[string]any, funcs template.FuncMap) []string {
	seen := map[string]bool{ObjectVariable: true}
	for k := range data {
		seen[k] = true
	}
	for name := range valueFuncs(funcs) {
		seen[name] = true
	}
	out := make([]string, 0, len(seen))
	for k := range seen {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// kelNames are the names of KEL's own template functions.
var kelNames = sync.OnceValue(func() map[string]bool {
	out := map[string]bool{}
	for name := range kel.FuncMap() {
		out[name] = true
	}
	return out
})

// valueFuncs are funcs' functions that take no arguments and are not KEL's:
// a Blueprint's own functions and values, which CEL reads as names.
func valueFuncs(funcs template.FuncMap) map[string]any {
	out := map[string]any{}
	for name, fn := range funcs {
		if kelNames()[name] {
			continue
		}
		t := reflect.TypeOf(fn)
		if t == nil || t.Kind() != reflect.Func || t.NumIn() != 0 || t.NumOut() == 0 {
			continue
		}
		out[name] = fn
	}
	return out
}

// activation resolves CEL's names: a data key, object, or a value function,
// called when the expression reads it.
type activation struct {
	data  map[string]any
	funcs template.FuncMap
}

var _ interpreter.Activation = (*activation)(nil)

func (a *activation) ResolveName(name string) (any, bool) {
	if v, ok := a.data[name]; ok {
		return v, true
	}
	if name == ObjectVariable {
		return a.data, true
	}
	fn, ok := a.funcs[name]
	if !ok || kelNames()[name] {
		return nil, false
	}
	t := reflect.TypeOf(fn)
	if t == nil || t.Kind() != reflect.Func || t.NumIn() != 0 || t.NumOut() == 0 {
		return nil, false
	}
	return reflect.ValueOf(fn).Call(nil)[0].Interface(), true
}

func (a *activation) Parent() interpreter.Activation { return nil }

// program returns expr compiled for vars, compiling it on first use.
func (c *celConfig) program(expr string, vars []string) (cel.Program, error) {
	envKey := strings.Join(vars, ",")
	prgKey := envKey + "\x00" + expr

	c.mu.Lock()
	defer c.mu.Unlock()
	if prg, ok := c.programs[prgKey]; ok {
		return prg, nil
	}
	env, ok := c.envs[envKey]
	if !ok {
		var err error
		if env, err = kelcel.Env(vars, c.opts...); err != nil {
			return nil, err
		}
		c.envs[envKey] = env
	}
	ast, iss := env.Compile(expr)
	if iss.Err() != nil {
		return nil, fmt.Errorf("compiling %q: %w", expr, iss.Err())
	}
	prg, err := env.Program(ast)
	if err != nil {
		return nil, fmt.Errorf("compiling %q: %w", expr, err)
	}
	c.programs[prgKey] = prg
	return prg, nil
}

// keys returns m's keys, sorted.
func keys(m map[string]any) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// Check validates value without data, by how it is written: a template with
// kel.Check against funcs (KEL's when nil), a ${ } expression with
// kelcel.Check against vars (its data keys; when nil, every name it uses is
// taken as a variable, so functions and their arguments are still checked),
// anything else not at all. It is the one check for every place a resolver
// value is declared.
func Check(value string, funcs template.FuncMap, vars []string) error {
	switch {
	case structured.IsCEL(value):
		expr := structured.CELExpression(value)
		if vars == nil {
			names, err := identifiers(expr)
			if err != nil {
				return fmt.Errorf("parsing %q: %w", value, err)
			}
			vars = names
		} else {
			vars = celVariables(toSet(vars), funcs)
		}
		return kelcel.Check(expr, vars)
	case structured.IsTemplate(value):
		return kel.Check(value, funcs)
	}
	return nil
}

// identifiers are the names expr uses as variables, from its parsed form.
func identifiers(expr string) ([]string, error) {
	env, err := kelcel.Env(nil)
	if err != nil {
		return nil, err
	}
	parsed, iss := env.Parse(expr)
	if iss.Err() != nil {
		return nil, iss.Err()
	}
	seen := map[string]bool{}
	var out []string
	for _, e := range celast.MatchDescendants(celast.NavigateAST(parsed.NativeRep()), celast.KindMatcher(celast.IdentKind)) {
		if name := e.AsIdent(); !seen[name] {
			seen[name] = true
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out, nil
}

// toSet is names as the keys of a map, for celVariables.
func toSet(names []string) map[string]any {
	out := make(map[string]any, len(names))
	for _, n := range names {
		out[n] = nil
	}
	return out
}
