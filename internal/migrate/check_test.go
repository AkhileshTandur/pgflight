package migrate

import "testing"

func TestSafetyRules(t *testing.T) {
	cases := []struct {
		name, sql string
		want      bool
	}{
		{"create", "-- +goose Up\nCREATE TABLE users(id bigint);\n-- +goose Down\nDROP TABLE users;", false},
		{"alter", "-- +goose Up\nALTER TABLE users ADD COLUMN email text;", true},
		{"index", "-- +goose Up\nCREATE INDEX idx ON users(id);", true},
		{"concurrent", "-- +goose NO TRANSACTION\n-- +goose Up\nCREATE INDEX CONCURRENTLY idx ON users(id);", false},
		{"transaction", "-- +goose Up\nCREATE INDEX CONCURRENTLY idx ON users(id);", true},
		{"override", "-- +goose Up\nSET lock_timeout = 0;", true},
		{"comment", "-- +goose Up\n-- DROP TABLE users;\nSELECT 1;", false},
		{"mixed-indexes", "-- +goose NO TRANSACTION\n-- +goose Up\nCREATE INDEX CONCURRENTLY good ON users(id);\nCREATE INDEX bad ON users(id);", true},
		{"truncate", "-- +goose Up\nTRUNCATE users;", true},
		{"procedural", "-- +goose Up\nCALL backfill();", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := len(CheckSQL("test.sql", c.sql)) > 0; got != c.want {
				t.Fatalf("findings=%v, want risk %v", CheckSQL("test.sql", c.sql), c.want)
			}
		})
	}
}
