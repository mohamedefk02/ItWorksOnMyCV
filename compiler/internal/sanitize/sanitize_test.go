package sanitize

import (
	"strings"
	"testing"
)

func TestScanTeX(t *testing.T) {
	safe := `% \write18{echo safe comment}
\documentclass{article}
\begin{document}
Hello world \% 100\% safe!
\input{sections/exp.tex}
\end{document}`
	if findings := ScanTeX("main.tex", []byte(safe)); len(findings) != 0 {
		t.Fatalf("expected no findings for safe tex, got: %v", findings)
	}

	unsafe := []string{
		`\immediate\write18{id}`,
		`\input{|cat /etc/passwd}`,
		`\input{/etc/passwd}`,
		`\openout1=/tmp/pwn`,
		`\input{../secret.tex}`,
		`\directlua{os.execute("id")}`,
	}
	for _, sample := range unsafe {
		findings := ScanTeX("evil.tex", []byte(sample))
		if len(findings) == 0 {
			t.Fatalf("expected finding for unsafe sample %q", sample)
		}
		if !strings.Contains(findings[0], "blocked directive") {
			t.Fatalf("unexpected finding text: %s", findings[0])
		}
	}
}
