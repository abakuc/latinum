package approval

import (
	"strings"
	"testing"
)

func TestDirectory(t *testing.T) {
	d, err := Original()
	if err != nil {
		t.Fatal(err)
	}
	d.Workspaces[1].Members[2].Role = "reviewer"
	if d.role("north/gbp", "alice") != "maker" || d.role("south/gbp", "alice") != "reviewer" {
		t.Fatal("scope leaked")
	}
	for _, pair := range [][2]string{
		{"id: deputy", "id: owner"},
		{"id: alice", "id: ../alice"},
		{"role: maker", "role: reviewer"},
		{"role: reviewer", "role: maker"},
		{"role: admin", "role: maker"},
		{"role: maker", "role: superuser"},
		{"role: maker", "role: maker, permissions: all"},
		{"south/gbp", "north/gbp"},
		{"north/gbp", "north/eur"},
	} {
		bad := strings.Replace(string(original), pair[0], pair[1], 1)
		if _, err := ParseDirectory([]byte(bad)); err == nil {
			t.Errorf("accepted %s", pair[1])
		}
	}
	if _, err := ParseDirectory(append(original, []byte("\n---\n{}")...)); err == nil {
		t.Fatal("ignored second document")
	}
}
