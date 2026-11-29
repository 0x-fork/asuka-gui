package windows_test

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/egoist/asuka/internal/symbolscan"
)

var symbolEntryRe = regexp.MustCompile(`\{"([^"]+)", 0x([0-9A-Fa-f]{4})\}`)

// symbolTable is src/symbols.c's table, SF Symbol name -> Segoe Fluent
// Icons code point, in its order.
func symbolTable(t *testing.T) ([]string, map[string]uint16) {
	t.Helper()
	src, err := os.ReadFile(filepath.Join("src", "symbols.c"))
	if err != nil {
		t.Fatal(err)
	}
	_, table, _ := strings.Cut(string(src), "static const symbol symbols[] = {")
	table, _, _ = strings.Cut(table, "};")
	var names []string
	m := map[string]uint16{}
	for _, e := range symbolEntryRe.FindAllStringSubmatch(table, -1) {
		g, _ := strconv.ParseUint(e[2], 16, 16)
		names = append(names, e[1])
		m[e[1]] = uint16(g)
	}
	if len(m) == 0 {
		t.Fatal("symbols.c: no symbols")
	}
	return names, m
}

// TestSymbolTable checks symbols.c's table is what its bsearch needs:
// sorted by strcmp, each name once, and every glyph in Segoe Fluent Icons'
// private use area.
func TestSymbolTable(t *testing.T) {
	names, table := symbolTable(t)
	if len(table) != len(names) {
		t.Errorf("symbols.c: %d entries, %d names: a name is there twice", len(names), len(table))
	}
	if !sort.StringsAreSorted(names) {
		for i := 1; i < len(names); i++ {
			if names[i-1] >= names[i] {
				t.Errorf("symbols.c: %q comes before %q: not sorted (bsearch misses it)", names[i-1], names[i])
			}
		}
	}
	for name, g := range table {
		if g < 0xE000 || g > 0xF8FF {
			t.Errorf("symbols.c: %s's glyph U+%04X is outside the private use area Segoe Fluent Icons draws in", name, g)
		}
	}
}

// TestSymbolNamesUsed checks every symbol name the docs, the examples, the
// template and the std and platform packages use is one the Windows host
// draws (src/symbols.c, resolved as wh_directed_glyph does: the name, else
// it without .fill, and forward and backward as right and left): a name
// outside its table shows nothing.
func TestSymbolNamesUsed(t *testing.T) {
	_, table := symbolTable(t)
	used, err := symbolscan.Used(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	if len(used) < 50 {
		t.Fatalf("found only %d symbol names: is the scan broken?", len(used))
	}
	plain := func(name string) bool {
		return table[name] != 0 || table[strings.TrimSuffix(name, ".fill")] != 0
	}
	sided := func(name string) string {
		parts := strings.Split(name, ".")
		for i, p := range parts {
			switch p {
			case "forward":
				parts[i] = "right"
			case "backward":
				parts[i] = "left"
			}
		}
		return strings.Join(parts, ".")
	}
	var missing []string
	for name, where := range used {
		if plain(name) || plain(sided(name)) {
			continue
		}
		missing = append(missing, name+" ("+where[0]+")")
	}
	sort.Strings(missing)
	for _, m := range missing {
		t.Errorf("symbol %s: not in the Windows host's table (platform/windows/src/symbols.c)", m)
	}
}
