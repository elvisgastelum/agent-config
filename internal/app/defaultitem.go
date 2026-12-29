package app

// DefaultItem is the id of the item a user-scope install brings on its own;
// empty means none. Nothing reads it yet. It is set at build time with
// -ldflags "-X github.com/elvisgastelum/agent-config/internal/app.DefaultItem=<id>".
var DefaultItem = ""
