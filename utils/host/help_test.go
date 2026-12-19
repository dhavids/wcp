package host

import "testing"

func TestHelpTextCoversEverySubcommand(t *testing.T) {
	text := helpText()
	for _, want := range []string{
		"server serve", "server --add-user", "server --set-retention",
		"server --set-quota", "server --setup",
		"-data-dir", "-addr", "-mode", "-container",
	} {
		if !contains(text, want) {
			t.Fatalf("expected help text to mention %q, got:\n%s", want, text)
		}
	}
}
