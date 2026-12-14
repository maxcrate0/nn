package nnui

import (
	"strings"
	"testing"
)

func TestTranspileNNUIBasicAndState(t *testing.T) {
	src := `
app "Teste" (width: 640, height: 480, theme: light) {
    state i32 count = 0;
    state f32 ratio = 0.5f;
    state bool ok = true;

    Column(gap: 10, padding: 16) {
        Heading("Titulo")
        Label("Contagem: {count}")
        Button("Somar") {
            count += 1;
        }
        if (ok) {
            Badge("OK", color: success)
        } else {
            Badge("OFF", color: danger)
        }
        Slider("Razao", value: ratio, min: 0.0f, max: 1.0f, width: 200)
        Checkbox("Ativo", value: ok)
    }
}
`
	out, err := TranspileNNUI(src, "../std")
	if err != nil {
		t.Fatalf("TranspileNNUI error: %v", err)
	}
	checks := []string{
		`import "../std/ui/controls.nn";`,
		`import "../std/ui/charts.nn";`,
		`struct _NnuiState`,
		`public i32 count;`,
		`ThemeLight()`,
		`ui.BeginColumn(10, 16);`,
		`UiHeading(ui, "Titulo");`,
		`snprintf(`,
		`st.count += 1;`,
		`UiSliderFloat(ui, "Razao", &st.ratio, 0.0f, 1.0f, 200);`,
		`UiCheckbox(ui, "Ativo", &st.ok);`,
	}
	for _, c := range checks {
		if !strings.Contains(out, c) {
			t.Fatalf("expected %q in transpiled output:\n%s", c, out)
		}
	}
	if strings.Contains(out, `import "../std/ui.nn";`) {
		t.Fatal("generated code imports the legacy UI bundle")
	}
}
