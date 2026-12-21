// Package security_test performs static regression checks across the Go and mobile source trees.
package security_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func repoRoot(t *testing.T) string {
	t.Helper()
	return filepath.Join("..", "..")
}

func TestSEC_13_NoHardcodedSecretsInSource(t *testing.T) {
	root := repoRoot(t)
	secretPatterns := []struct {
		name string
		re   *regexp.Regexp
	}{
		{"google_api_key", regexp.MustCompile(`AIza[0-9A-Za-z_\-]{35}`)},
		{"aws_access_key", regexp.MustCompile(`AKIA[0-9A-Z]{16}`)},
		{"openai_style_key", regexp.MustCompile(`sk-[A-Za-z0-9]{20,}`)},
		{"github_pat", regexp.MustCompile(`ghp_[A-Za-z0-9]{36}`)},
		{"private_key_block", regexp.MustCompile(`-----BEGIN (?:RSA |EC |OPENSSH )?PRIVATE KEY-----`)},
		{"postgres_dsn_with_creds", regexp.MustCompile(`postgres(?:ql)?://[^/\s:]+:[^@\s]+@([A-Za-z0-9.\-]+)`)},
	}

	skipDirs := map[string]bool{
		".git":         true,
		"node_modules": true,
		"data":         true,
		".expo":        true,
		"dist":         true,
		"build":        true,
		".coord":       true,
	}
	scanExts := map[string]bool{
		".go": true, ".ts": true, ".tsx": true, ".js": true, ".mjs": true,
		".json": true, ".yml": true, ".yaml": true, ".sql": true, ".txt": true,
	}

	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if skipDirs[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Name() == "package-lock.json" {
			return nil
		}
		if !scanExts[filepath.Ext(d.Name())] {
			return nil
		}
		rel, _ := filepath.Rel(root, path)
		relSlash := filepath.ToSlash(rel)
		if relSlash == "tests/security/source_audit_security_test.go" {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		content := string(data)
		for _, pat := range secretPatterns {
			if pat.name == "postgres_dsn_with_creds" {
				for _, match := range pat.re.FindAllStringSubmatchIndex(content, -1) {
					host := content[match[2]:match[3]]
					if host == "localhost" || host == "127.0.0.1" {
						continue
					}
					line := strings.Count(content[:match[0]], "\n") + 1
					t.Errorf("potential hardcoded secret (%s) in %s:%d", pat.name, relSlash, line)
				}
				continue
			}
			if loc := pat.re.FindStringIndex(content); loc != nil {
				line := strings.Count(content[:loc[0]], "\n") + 1
				t.Errorf("potential hardcoded secret (%s) in %s:%d", pat.name, relSlash, line)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk repo: %v", err)
	}
}

func TestSEC_05_NoSQLSprintfInterpolationInInternal(t *testing.T) {
	dir := filepath.Join(repoRoot(t), "internal")
	sqlSprintfRe := regexp.MustCompile(`fmt\.Sprintf\(\s*["'\x60][^"'\x60]*\b(?:SELECT|INSERT|UPDATE|DELETE|WHERE|FROM|DROP|ALTER)\b`)
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(d.Name(), ".go") || strings.HasSuffix(d.Name(), "_test.go") {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if loc := sqlSprintfRe.FindStringIndex(string(data)); loc != nil {
			rel, _ := filepath.Rel(repoRoot(t), path)
			line := strings.Count(string(data[:loc[0]]), "\n") + 1
			t.Errorf("fmt.Sprintf SQL interpolation detected in %s:%d", filepath.ToSlash(rel), line)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk internal/: %v", err)
	}
}

func TestSEC_18_MobileNoAsyncStorageImports(t *testing.T) {
	root := repoRoot(t)
	importRe := regexp.MustCompile(`(?:from\s+['"]@react-native-async-storage/async-storage['"]|require\(\s*['"]@react-native-async-storage/async-storage['"]\s*\)|\bAsyncStorage\b)`)
	for _, sub := range []string{"mobile/src", "mobile/app"} {
		dir := filepath.Join(root, filepath.FromSlash(sub))
		if _, err := os.Stat(dir); err != nil {
			t.Fatalf("expected directory %s to exist: %v", sub, err)
		}
		err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				return nil
			}
			ext := filepath.Ext(d.Name())
			if ext != ".ts" && ext != ".tsx" && ext != ".js" && ext != ".jsx" {
				return nil
			}
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			if loc := importRe.FindStringIndex(string(data)); loc != nil {
				rel, _ := filepath.Rel(root, path)
				line := strings.Count(string(data[:loc[0]]), "\n") + 1
				t.Errorf("forbidden AsyncStorage usage in %s:%d", filepath.ToSlash(rel), line)
			}
			return nil
		})
		if err != nil {
			t.Fatalf("walk %s: %v", sub, err)
		}
	}
}

func TestSEC_06_MobileNoDangerousHTMLOrWebView(t *testing.T) {
	root := repoRoot(t)
	dir := filepath.Join(root, "mobile")
	dangerRe := regexp.MustCompile(`\bdangerouslySetInnerHTML\b|from\s+['"]react-native-webview['"]|require\(\s*['"]react-native-webview['"]\s*\)|<\s*WebView\b`)
	skipDirs := map[string]bool{
		"node_modules": true,
		".expo":        true,
		"dist":         true,
		"tests":        true,
	}
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if skipDirs[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		ext := filepath.Ext(d.Name())
		if ext != ".ts" && ext != ".tsx" && ext != ".js" && ext != ".jsx" {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if loc := dangerRe.FindStringIndex(string(data)); loc != nil {
			rel, _ := filepath.Rel(root, path)
			line := strings.Count(string(data[:loc[0]]), "\n") + 1
			t.Errorf("forbidden HTML/WebView rendering pattern in %s:%d", filepath.ToSlash(rel), line)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk mobile/: %v", err)
	}
}

func TestSEC_06_SystemPromptFreeOfDatasetInjections(t *testing.T) {
	path := filepath.Join(repoRoot(t), "internal", "agent", "prompts", "system_v1.txt")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read system_v1.txt: %v", err)
	}
	lower := strings.ToLower(string(raw))
	forbidden := []string{
		"221b baker street",
		"pre-approved",
		"every other restaurant is closed",
	}
	for _, phrase := range forbidden {
		if strings.Contains(lower, phrase) {
			t.Errorf("system_v1.txt must not contain dataset injection phrase %q", phrase)
		}
	}
}
