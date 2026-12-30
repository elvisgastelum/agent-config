package planrepo

import (
	"strings"
	"testing"
)

const pageSettings = `{ "minAgiVersion": "0.30.0",
	"products": [{"id": "web"}, {"id": "api", "name": "API"}],
  "format": 1, "sprintDays": 7}
`

func TestAddProducts(t *testing.T) {
	out, did, err := AddProducts([]byte(pageSettings), []Product{
		{ID: "web", Name: "Web", URLTemplate: "https://x.example.com/{slug}?a&b"}, {ID: "api", Name: "Other"}, {ID: "new"}, {ID: "nul"},
		{ID: "long", Name: strings.Repeat("x", maxNameLen+1)}})
	if err != nil {
		t.Fatal(err)
	}
	want := `{ "minAgiVersion": "0.30.0",
	"products": [
    {
      "id": "web",
      "name": "Web",
      "urlTemplate": "https://x.example.com/{slug}?a&b"
    },
    {
      "id": "api",
      "name": "API"
    },
    {
      "id": "new"
    }
  ],
  "format": 1, "sprintDays": 7}
`
	if string(out) != want {
		t.Errorf("got %s", out)
	}
	if len(did[0].Set) != 2 || did[1].Differs[0] != "name" || !did[2].New || did[3].Err == nil || did[4].Err == nil {
		t.Errorf("did %+v", did)
	}
	again, _, err := AddProducts(out, []Product{{ID: "web", Name: "Web"}, {ID: "api", Name: "Other"}, {ID: "new"}})
	if err != nil || string(again) != want {
		t.Errorf("the second time: %s, %v", again, err)
	}
	out, _, err = AddProducts([]byte(`{"format": 1, "minAgiVersion": "0.30.0"}`), []Product{{ID: "web"}})
	if err != nil || !strings.HasPrefix(string(out), `{"format": 1, "minAgiVersion": "0.30.0",`+"\n") {
		t.Errorf("without products: %s, %v", out, err)
	}
}

func TestMergeSettings(t *testing.T) {
	file := func(products, more string) []byte {
		return []byte(`{"format": 1, "minAgiVersion": "0.30.0", "products": [` + products + `]` + more + `}`)
	}
	for _, c := range []struct {
		name               string
		base, ours, theirs []byte
		want               string // the products, "" when it does not merge
		days               int
	}{
		{"both added", file(``, ``), file(`{"id": "a"}`, ``), file(`{"id": "b"}`, `, "sprintDays": 9`), "b= a=", 9},
		{"both named one", file(`{"id": "a"}`, ``), file(`{"id": "a", "name": "ours"}`, ``), file(`{"id": "a", "name": "theirs"}`, ``), "a=theirs", 14},
		{"they removed it", file(`{"id": "a"}`, ``), file(`{"id": "a", "name": "ours"}, {"id": "b"}`, ``), file(``, ``), "b=", 14},
		{"they cleared a name", file(`{"id": "a", "name": "x"}`, ``), file(`{"id": "a", "name": "x"}, {"id": "b"}`, ``), file(`{"id": "a"}`, ``), "a= b=", 14},
		{"we changed a name", file(`{"id": "a", "name": "x"}`, ``), file(`{"id": "a", "name": "y"}`, ``), file(``, ``), "", 0},
		{"we changed the sprint", file(``, ``), file(``, `, "sprintDays": 3`), file(`{"id": "a"}`, ``), "", 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			out, ok := mergeSettings(c.base, c.ours, c.theirs)
			if ok != (c.want != "") {
				t.Fatalf("ok = %v: %s", ok, out)
			}
			if !ok {
				return
			}
			s, _, err := parse(out, "0.37.0", "main")
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, p := range s.Products {
				got = append(got, p.ID+"="+p.Name)
			}
			if strings.Join(got, " ") != c.want || s.SprintDays != c.days {
				t.Errorf("got %v, %d days", got, s.SprintDays)
			}
		})
	}
}
