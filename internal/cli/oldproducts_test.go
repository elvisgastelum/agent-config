package cli

import (
	"encoding/json"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/products"
)

// saveProducts writes an old products.json, which only people and older agi write.
func saveProducts(t *testing.T, path string, f *products.File) {
	t.Helper()
	data, err := json.Marshal(struct {
		Version  int                `json:"version"`
		Products []products.Product `json:"products"`
		Company  *products.Company  `json:"company,omitempty"`
	}{1, append([]products.Product{}, f.Products...), f.Company})
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, path, string(data))
}
