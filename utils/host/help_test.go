package host

import "testing"

func TestHelpTextCoversEverySubcommand(t *testing.T) {
	text := helpText()
	for _, want := range []string{
		"server serve", "server --add-user", "server --set-retention",
		"server --set-quota", "server --set-routes", "-data-dir", "-addr",
	} {
		if !contains(text, want) {
			t.Fatalf("expected help text to mention %q, got:\n%s", want, text)
		}
	}
	if contains(text, "--setup") {
		t.Fatal("help text still lists --setup")
	}
}
