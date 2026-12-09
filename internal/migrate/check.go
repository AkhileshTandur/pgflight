package migrate

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

type Finding struct {
	File    string `json:"file"`
	Rule    string `json:"rule"`
	Message string `json:"message"`
}

var rules = []struct{ name, pattern, message string }{
	{"destructive", `\b(DROP\s+(TABLE|COLUMN|SCHEMA|DATABASE)|TRUNCATE)\b`, "destructive change: use an expand/contract release"},
	{"table-lock", `\bALTER\s+TABLE\b`, "ALTER TABLE takes a table lock; test under representative load"},
	{"blocking-index", ``, ""},
	{"rewrite", `\b(VACUUM\s+FULL|CLUSTER|REINDEX)\b`, "operation can block or rewrite a table"},
	{"guard-override", `\b(SET|RESET)\b`, "migration changes session settings; review timeout overrides"},
	{"dynamic-sql", `\b(DO|CALL|EXECUTE)\b`, "procedural SQL requires manual safety review"},
}

// This is deliberately a conservative lint, not a SQL parser or a safety proof.
// Only Up is inspected: destructive Down migrations are never run by this CLI.
func CheckSQL(file, source string) []Finding {
	up := strings.Split(source, "-- +goose Down")[0]
	lines := strings.Split(up, "\n")
	for i, line := range lines {
		if strings.HasPrefix(strings.TrimSpace(line), "--") {
			lines[i] = ""
		}
	}
	up = strings.ToUpper(strings.Join(lines, "\n"))
	result := []Finding{}
	for _, rule := range rules {
		if rule.name == "blocking-index" {
			for _, match := range regexp.MustCompile(`\bCREATE\s+(UNIQUE\s+)?INDEX\s+(\w+)`).FindAllStringSubmatch(up, -1) {
				if match[2] != "CONCURRENTLY" {
					result = append(result, Finding{file, rule.name, "use CREATE INDEX CONCURRENTLY in a NO TRANSACTION migration"})
				}
			}
			continue
		}
		if regexp.MustCompile(rule.pattern).MatchString(up) {
			result = append(result, Finding{file, rule.name, rule.message})
		}
	}
	if strings.Contains(up, "CONCURRENTLY") && !strings.Contains(source, "-- +goose NO TRANSACTION") {
		result = append(result, Finding{file, "transaction", "CONCURRENTLY requires -- +goose NO TRANSACTION"})
	}
	return result
}

func CheckDir(dir string) ([]Finding, error) {
	paths, err := filepath.Glob(filepath.Join(dir, "*.sql"))
	if err != nil {
		return nil, err
	}
	if len(paths) == 0 {
		return nil, fmt.Errorf("no SQL migrations in %s", dir)
	}
	result := []Finding{}
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		if !strings.Contains(string(data), "-- +goose Up") {
			return nil, fmt.Errorf("%s: missing goose Up directive", path)
		}
		result = append(result, CheckSQL(path, string(data))...)
	}
	return result, nil
}
