package prd

import (
	"testing"

	"github.com/elvisgastelum/agent-config/internal/products"
)

const tpl = "https://docs.soay-diatonic.ts.net/yoomi/{slug}"

func fixture(t *testing.T) (string, []products.Product, string) {
	t.Helper()
	dir := t.TempDir()
	p2 := writePRD(t, dir, "PRD-YOOMI-002.md", "PRD-YOOMI-002")
	writePRD(t, dir, "PRD-YOOMI-001.md", "PRD-YOOMI-001")
	list := []products.Product{
		{ID: "yoomi", PRDPath: dir, URLTemplate: tpl},
		{ID: "boxha", PRDPath: t.TempDir()},
	}
	return dir, list, p2
}

func TestFindByID(t *testing.T) {
	_, list, want := fixture(t)
	got, err := Find(list, "prd-yoomi-002")
	if err != nil || got != want {
		t.Errorf("got %q err %v want %q", got, err, want)
	}
}

func TestFindByURL(t *testing.T) {
	_, list, want := fixture(t)
	for _, u := range []string{tpl[:len(tpl)-6] + "prd-yoomi-002#r4", tpl[:len(tpl)-6] + "prd-yoomi-002?x=1#r4", tpl[:len(tpl)-6] + "PRD-YOOMI-002", tpl[:len(tpl)-6] + "prd-yoomi-002/", tpl[:len(tpl)-6] + "prd-yoomi-002/#r4"} {
		got, err := Find(list, u)
		if err != nil || got != want {
			t.Errorf("%s: got %q err %v", u, got, err)
		}
	}
}

func TestFindByURLProductPlaceholderNoNetwork(t *testing.T) {
	dir, _, want := fixture(t)
	list := []products.Product{{ID: "yoomi", PRDPath: dir, URLTemplate: "https://docs.invalid/{product}/{slug}"}}
	got, err := Find(list, "https://docs.invalid/yoomi/prd-yoomi-002#r1")
	if err != nil || got != want {
		t.Errorf("got %q err %v", got, err)
	}
	// {product} is substituted, so another product segment does not match.
	_, err = Find(list, "https://docs.invalid/other/prd-yoomi-002")
	if err == nil || err.Error() != `no product url_template matches "https://docs.invalid/other/prd-yoomi-002"` {
		t.Errorf("got %v", err)
	}
}

func TestFindByURLUnknown(t *testing.T) {
	_, list, _ := fixture(t)
	u := "https://example.com/yoomi/prd-yoomi-002"
	_, err := Find(list, u)
	if err == nil || err.Error() != `no product url_template matches "`+u+`"` {
		t.Errorf("got %v", err)
	}
}

func TestFindURLSchemeCaseInsensitive(t *testing.T) {
	_, list, _ := fixture(t)
	u := "HTTPS://example.com/yoomi/prd-yoomi-002"
	_, err := Find(list, u)
	if err == nil || err.Error() != `no product url_template matches "`+u+`"` {
		t.Errorf("got %v", err)
	}
}

func TestFindByURLNoFile(t *testing.T) {
	dir, list, _ := fixture(t)
	_, err := Find(list, "https://docs.soay-diatonic.ts.net/yoomi/prd-yoomi-099")
	want := `no PRD file for slug "prd-yoomi-099" in ` + dir
	if err == nil || err.Error() != want {
		t.Errorf("got %v want %s", err, want)
	}
}

func TestFindByURLAmbiguous(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	list := []products.Product{{ID: "a", PRDPath: a, URLTemplate: "https://h/{slug}"}, {ID: "b", PRDPath: b, URLTemplate: "https://h/{slug}"}}
	_, err := Find(list, "https://h/x")
	want := `url "https://h/x" matches the url_template of more than one product: a, b`
	if err == nil || err.Error() != want {
		t.Errorf("got %v", err)
	}
}

func TestFindByIDErrors(t *testing.T) {
	dir, list, _ := fixture(t)
	_, err := Find(list, "PRD-NOPE-001")
	if err == nil || err.Error() != `no product has the id prefix of "PRD-NOPE-001"; see agent-config products list` {
		t.Errorf("got %v", err)
	}
	_, err = Find(list, "PRD-YOOMI-077")
	if err == nil || err.Error() != `no PRD with id "PRD-YOOMI-077" in `+dir {
		t.Errorf("got %v", err)
	}
}

func TestFindByIDLongestPrefix(t *testing.T) {
	d1, d2 := t.TempDir(), t.TempDir()
	want := writePRD(t, d2, "x.md", "PRD-YOOMI-POS-001")
	writePRD(t, d1, "y.md", "PRD-YOOMI-001")
	list := []products.Product{{ID: "yoomi", PRDPath: d1}, {ID: "yoomi-pos", PRDPath: d2}}
	got, err := FindByID(list, "PRD-YOOMI-POS-001")
	if err != nil || got != want {
		t.Errorf("got %q err %v", got, err)
	}
}
