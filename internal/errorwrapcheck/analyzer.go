// Package errorwrapcheck implements a go/analysis analyzer that checks
// fmt.Errorf calls for proper %w error wrapping.
package errorwrapcheck

import (
	"errors"
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"unicode"

	"golang.org/x/tools/go/analysis"
)

var Analyzer = &analysis.Analyzer{
	Name: "errorwrapcheck",
	Doc:  "reports fmt.Errorf calls that format an error without wrapping it",
	Run:  run,
}

func lookupErrorInterface() (*types.Interface, error) {
	errObj := types.Universe.Lookup("error")
	if errObj == nil {
		return nil, errors.New("universe error type not found")
	}
	iface, ok := errObj.Type().Underlying().(*types.Interface)
	if !ok {
		return nil, errors.New("universe error type is not an interface")
	}
	return iface, nil
}

func run(pass *analysis.Pass) (any, error) {
	errIface, err := lookupErrorInterface()
	if err != nil {
		return nil, err
	}
	for _, file := range pass.Files {
		ast.Inspect(file, func(node ast.Node) bool {
			inspectErrorfCall(pass, errIface, node)
			return true
		})
	}
	return nil, nil //nolint:nilnil // go/analysis Analyzer.Run returns (nil, nil) when no analysis result is produced
}

func inspectErrorfCall(pass *analysis.Pass, errIface *types.Interface, node ast.Node) {
	call, ok := node.(*ast.CallExpr)
	if !ok || !isFmtErrorf(pass, call) || len(call.Args) < 2 {
		return
	}
	format, known := staticString(pass, call.Args[0])
	if !known || hasWrappingVerb(format) {
		return
	}
	if hasErrorArgument(pass, errIface, call.Args[1:]) {
		pass.Reportf(call.Pos(), "fmt.Errorf formats an error without %%w")
	}
}

func hasErrorArgument(pass *analysis.Pass, errIface *types.Interface, args []ast.Expr) bool {
	for _, argument := range args {
		argumentType := pass.TypesInfo.TypeOf(argument)
		if argumentType != nil && types.Implements(argumentType, errIface) {
			return true
		}
	}
	return false
}

func isFmtErrorf(pass *analysis.Pass, call *ast.CallExpr) bool {
	selector, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	function, ok := pass.TypesInfo.Uses[selector.Sel].(*types.Func)
	return ok && function.Pkg() != nil && function.Pkg().Path() == "fmt" && function.Name() == "Errorf"
}

func staticString(pass *analysis.Pass, expression ast.Expr) (string, bool) {
	if value := pass.TypesInfo.Types[expression].Value; value != nil && value.Kind() == constant.String {
		return constant.StringVal(value), true
	}
	binary, ok := expression.(*ast.BinaryExpr)
	if !ok || binary.Op != token.ADD {
		return "", false
	}
	left, leftKnown := staticString(pass, binary.X)
	right, rightKnown := staticString(pass, binary.Y)
	if leftKnown && rightKnown {
		return left + right, true
	}
	if leftKnown && hasWrappingVerb(left) {
		return left, true
	}
	if rightKnown && hasWrappingVerb(right) {
		return right, true
	}
	return "", false
}

func hasWrappingVerb(format string) bool {
	for index := 0; index < len(format); index++ {
		if format[index] != '%' {
			continue
		}
		index++
		if index < len(format) && format[index] == '%' {
			continue
		}
		for ; index < len(format); index++ {
			if unicode.IsLetter(rune(format[index])) {
				if format[index] == 'w' {
					return true
				}
				break
			}
		}
	}
	return false
}
