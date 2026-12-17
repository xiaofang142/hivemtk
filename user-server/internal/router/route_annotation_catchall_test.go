package router

import (
	"go/ast"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRouteAnnotations_ExplicitCatchAllKeepsHandlerOwnership(t *testing.T) {
	previousRoot := annotationScanRoot
	annotationScanRoot = t.TempDir()
	t.Cleanup(func() { annotationScanRoot = previousRoot })
	source := "package fixture\n" +
		"type CallbackController struct{}\n" +
		"// " + routerDocToken + " /api/callbacks/{delivery} [post]\n" +
		"// @x-gin-route \"/api/callbacks/*delivery\"\n" +
		"func (*CallbackController) Ingest() {}\n"
	if err := os.WriteFile(filepath.Join(annotationScanRoot, "callback.go"), []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	annotations := collectAnnotations(t)
	if len(annotations) != 1 {
		t.Fatalf("expected one declared route: %+v", annotations)
	}
	annotation := annotations[0]
	if annotation.key != "POST /api/callbacks/*delivery" || annotation.raw != "/api/callbacks/{delivery}" || annotation.handlerOf != "(*CallbackController).Ingest" {
		t.Fatalf("explicit runtime route must retain documented subset and owner: %+v", annotation)
	}
	if handlerNames("fixture.(*OtherController).Ingest-fm", annotation.handlerOf) {
		t.Fatal("explicit runtime mapping cannot change the owning handler")
	}
}

func TestRouteAnnotations_CatchAllDoesNotMatchOrdinaryParameter(t *testing.T) {
	if routeShape("/api/callbacks/*delivery") == routeShape("/api/callbacks/{delivery}") {
		t.Fatal("catch-all and one-segment route must remain distinct without an explicit declaration")
	}
}

func TestRouteAnnotations_RejectsInvalidCatchAllDeclaration(t *testing.T) {
	for _, scenario := range []struct {
		name        string
		declaration string
	}{
		{name: "different_prefix", declaration: `"/api/other/*delivery"`},
		{name: "different_parameter", declaration: `"/api/callbacks/*provider"`},
		{name: "ordinary_parameter", declaration: `"/api/callbacks/:delivery"`},
		{name: "extra_segment", declaration: `"/api/callbacks/*delivery/extra"`},
		{name: "non_string", declaration: `{"path":"/api/callbacks/*delivery"}`},
		{name: "empty_string", declaration: `""`},
		{name: "invalid_json", declaration: `/api/callbacks/*delivery`},
		{name: "duplicate_extension", declaration: `"/api/callbacks/*delivery"` + "\n// @x-gin-route \"/api/callbacks/*delivery\""},
		{name: "multiple_routes", declaration: `"/api/callbacks/*delivery"` + "\n// " + routerDocToken + " /api/callbacks/{delivery} [get]"},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			comments := []*ast.Comment{{Text: "// " + routerDocToken + " /api/callbacks/{delivery} [post]"}}
			for _, line := range strings.Split("// @x-gin-route "+scenario.declaration, "\n") {
				comments = append(comments, &ast.Comment{Text: line})
			}
			if _, err := explicitCatchAllRoute(&ast.CommentGroup{List: comments}); err == nil {
				t.Fatal("无效的运行时映射必须被拒绝")
			}
		})
	}
	if _, err := explicitCatchAllRoute(&ast.CommentGroup{List: []*ast.Comment{{Text: `// @x-gin-route "/api/callbacks/*delivery"`}}}); err == nil {
		t.Fatal("没有接口注解的映射必须被拒绝")
	}
}
