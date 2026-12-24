package selfupdate

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/elvisgastelum/agent-config/internal/config"
	"github.com/elvisgastelum/agent-config/internal/version"
)

// ReceiptName is the install receipt written next to agi (docs/install.md, "Receipt").
const ReceiptName = "agi.receipt.json"

// Receipt is the install receipt install.sh and install.ps1 write, and
// self-update rewrites after a swap or a channel switch.
//
// Channel is the legacy field that older binaries and the install scripts
// read: stable, or pre for any other channel. ChannelName and Line are the
// channel and release line self-update follows; ReadReceipt fills them from
// Channel and main when the receipt predates them.
type Receipt struct {
	Schema      int    `json:"schema"`
	Method      string `json:"method"`
	Channel     string `json:"channel"`
	ChannelName string `json:"channel_name,omitempty"`
	Line        string `json:"line,omitempty"`
	// Branch, Checkout and Commit are set for a build from a git branch only (see BranchBuild).
	// ChannelName and Line then keep the release channel to go back to, so that an agi that does not
	// know these fields can still read the receipt; it refuses to update a branch build's version.
	Branch      string `json:"branch,omitempty"`
	Checkout    string `json:"checkout,omitempty"`
	Commit      string `json:"commit,omitempty"`
	Version     string `json:"version"`
	Repo        string `json:"repo"`
	Asset       string `json:"asset"`
	SHA256      string `json:"sha256"`
	Signature   string `json:"signature"`
	InstalledAt string `json:"installed_at"`
}

// SignatureSigstore is the receipt signature value for a release checked by
// internal/verify (Sigstore bundle and checksum, natively).
const SignatureSigstore = "sigstore"

// SignatureUnsigned is the receipt signature value of a branch build: nobody signed it. Asset is
// empty then, and SHA256 is that of the binary.
const SignatureUnsigned = "unsigned"

// maxReceiptSize bounds the receipt read; a real one is a few hundred bytes.
const maxReceiptSize = 64 << 10

// ReadReceipt reads and checks the receipt at path. It fails on a missing,
// oversized or malformed file, an unknown schema, channel or line. The
// returned receipt has ChannelName in canonical form (channel_name when set,
// else channel, where pre means development) and Line set (main when absent).
func ReadReceipt(path string) (Receipt, error) {
	st, err := os.Lstat(path)
	if err != nil {
		return Receipt{}, err
	}
	if !st.Mode().IsRegular() {
		return Receipt{}, fmt.Errorf("%s is not a regular file", path)
	}
	if st.Size() > maxReceiptSize {
		return Receipt{}, fmt.Errorf("%s is too large to be a receipt", path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return Receipt{}, err
	}
	var r Receipt
	if err := json.Unmarshal(data, &r); err != nil {
		return Receipt{}, fmt.Errorf("%s: %w", path, err)
	}
	if r.Schema != 1 {
		return Receipt{}, fmt.Errorf("%s: unsupported receipt schema %d", path, r.Schema)
	}
	if r.Channel != ChannelStable && r.Channel != ChannelPre {
		return Receipt{}, fmt.Errorf("%s: unknown channel %q", path, r.Channel)
	}
	name := r.ChannelName
	if name == "" {
		name = r.Channel
	}
	canonical, err := ParseChannel(name)
	if err != nil {
		return Receipt{}, fmt.Errorf("%s: %w", path, err)
	}
	r.ChannelName = canonical
	if r.Line == "" {
		r.Line = version.LineMain
	}
	if !version.IsLine(r.Line) {
		return Receipt{}, fmt.Errorf("%s: unknown release line %q", path, r.Line)
	}
	if r.Branch != "" || r.Checkout != "" || r.Commit != "" {
		if err := r.Follows().Check(); err != nil {
			return Receipt{}, fmt.Errorf("%s: %w", path, err)
		}
		if !version.IsCommit(r.Commit) || r.Signature != SignatureUnsigned {
			return Receipt{}, fmt.Errorf("%s: the record of the branch build is incomplete", path)
		}
	}
	return r, nil
}

// Follows is the channel self-update follows from r, in the form the config saves: a branch build,
// or a release channel with its line.
func (r Receipt) Follows() config.Channel {
	if r.Branch != "" || r.Checkout != "" || r.Commit != "" {
		return config.Channel{Name: config.ChannelBranch, Branch: r.Branch, Checkout: r.Checkout}
	}
	return config.Channel{Name: r.ChannelName, Line: r.Line}
}

// legacyChannel is the channel field value for a canonical channel name:
// older binaries and the install scripts know only stable and pre.
func legacyChannel(name string) string {
	if name == ChannelStable {
		return ChannelStable
	}
	return ChannelPre
}

// follow records line and the canonical channel name of a release in r, with the
// legacy channel field older binaries read.
func (r *Receipt) follow(line, channel string) {
	r.Branch, r.Checkout, r.Commit = "", "", ""
	r.Line, r.ChannelName, r.Channel = line, channel, legacyChannel(channel)
}

// marshal writes the receipt in install.sh's field order and layout, with
// channel_name, line and the fields of a branch build after channel when they
// are set.
func (r Receipt) marshal() []byte {
	var b strings.Builder
	field := func(k, v string, last bool) {
		q, _ := json.Marshal(v)
		b.WriteString("  " + strconv.Quote(k) + ": " + string(q))
		if !last {
			b.WriteString(",")
		}
		b.WriteString("\n")
	}
	b.WriteString("{\n")
	b.WriteString("  \"schema\": " + strconv.Itoa(r.Schema) + ",\n")
	field("method", r.Method, false)
	field("channel", r.Channel, false)
	if r.ChannelName != "" {
		field("channel_name", r.ChannelName, false)
	}
	if r.Line != "" {
		field("line", r.Line, false)
	}
	if r.Branch != "" {
		field("branch", r.Branch, false)
		if r.Checkout != "" {
			field("checkout", r.Checkout, false)
		}
		field("commit", r.Commit, false)
	}
	field("version", r.Version, false)
	field("repo", r.Repo, false)
	field("asset", r.Asset, false)
	field("sha256", r.SHA256, false)
	field("signature", r.Signature, false)
	field("installed_at", r.InstalledAt, true)
	b.WriteString("}\n")
	return []byte(b.String())
}

// stageReceipt writes r to a temporary file next to path and returns its
// name; commitReceipt renames it over path.
func stageReceipt(path string, r Receipt) (string, error) {
	f, err := os.CreateTemp(filepath.Dir(path), "."+ReceiptName+".update-*")
	if err != nil {
		return "", fmt.Errorf("could not write the install receipt: %w", err)
	}
	name := f.Name()
	_, werr := f.Write(r.marshal())
	cerr := f.Close()
	if err := errors.Join(werr, cerr); err != nil {
		_ = os.Remove(name)
		return "", fmt.Errorf("could not write the install receipt: %w", err)
	}
	if err := os.Chmod(name, 0o644); err != nil {
		_ = os.Remove(name)
		return "", fmt.Errorf("could not write the install receipt: %w", err)
	}
	return name, nil
}

// writeReceipt replaces the receipt at path atomically.
func writeReceipt(path string, r Receipt) error {
	staged, err := stageReceipt(path, r)
	if err != nil {
		return err
	}
	if err := os.Rename(staged, path); err != nil {
		_ = os.Remove(staged)
		return fmt.Errorf("could not write the install receipt %s: %w", path, err)
	}
	return nil
}

// receiptTime formats t as install.sh does.
func receiptTime(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05Z") }
