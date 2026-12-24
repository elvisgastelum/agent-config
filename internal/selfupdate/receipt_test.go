package selfupdate

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/elvisgastelum/agent-config/internal/version"
)

// oldReceipt is the receipt as binaries before channel_name and line read it:
// unknown fields are ignored, the schema must be 1 and channel stable or pre.
type oldReceipt struct {
	Schema      int    `json:"schema"`
	Method      string `json:"method"`
	Channel     string `json:"channel"`
	Version     string `json:"version"`
	Repo        string `json:"repo"`
	Asset       string `json:"asset"`
	SHA256      string `json:"sha256"`
	Signature   string `json:"signature"`
	InstalledAt string `json:"installed_at"`
}

func readOld(t *testing.T, data []byte) oldReceipt {
	t.Helper()
	var r oldReceipt
	if err := json.Unmarshal(data, &r); err != nil {
		t.Fatalf("old parser: %v\n%s", err, data)
	}
	if r.Schema != 1 || (r.Channel != ChannelStable && r.Channel != ChannelPre) {
		t.Fatalf("old parser refuses schema %d channel %q:\n%s", r.Schema, r.Channel, data)
	}
	return r
}

func writeReceiptFile(t *testing.T, data string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), ReceiptName)
	if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func sampleReceipt() Receipt {
	return Receipt{
		Schema: 1, Method: "install.sh", Version: "0.31.0-alpha.1", Repo: archivedRepo,
		Asset: "agent-config_0.31.0-alpha.1_linux_amd64.tar.gz", SHA256: strings.Repeat("cd", 32),
		Signature: SignatureSigstore, InstalledAt: "2026-02-03T04:05:06Z",
	}
}

func TestReceiptRoundTrip(t *testing.T) {
	want := sampleReceipt()
	want.follow(version.LineGueyp, ChannelExperimental)
	data := want.marshal()
	got, err := ReadReceipt(writeReceiptFile(t, string(data)))
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	last := -1
	for _, k := range []string{"schema", "method", "channel", "channel_name", "line", "version", "repo", "asset", "sha256", "signature", "installed_at"} {
		i := strings.Index(string(data), `"`+k+`"`)
		if i <= last {
			t.Fatalf("field %s out of order in:\n%s", k, data)
		}
		last = i
	}
	if !strings.Contains(string(data), `"method": "install.sh"`) {
		t.Fatalf("install.sh --uninstall greps for the method line:\n%s", data)
	}
}

// A receipt self-update writes stays readable by older binaries: they get
// stable or pre in channel and ignore the new fields.
func TestNewReceiptReadByOldParser(t *testing.T) {
	for channel, legacy := range map[string]string{
		ChannelStable:       ChannelStable,
		ChannelDevelopment:  ChannelPre,
		ChannelExperimental: ChannelPre,
	} {
		for _, line := range []string{version.LineMain, version.LineGueyp} {
			r := sampleReceipt()
			r.follow(line, channel)
			old := readOld(t, r.marshal())
			want := oldReceipt{
				Schema: 1, Method: r.Method, Channel: legacy, Version: r.Version, Repo: r.Repo,
				Asset: r.Asset, SHA256: r.SHA256, Signature: r.Signature, InstalledAt: r.InstalledAt,
			}
			if old != want {
				t.Errorf("%s/%s: old parser got %+v, want %+v", line, channel, old, want)
			}
		}
	}
}

// A receipt written before channel_name and line (by install.sh, install.ps1
// or an older self-update) reads with the channel derived and line main.
func TestOldReceiptReadByNewParser(t *testing.T) {
	for legacy, want := range map[string]string{ChannelStable: ChannelStable, ChannelPre: ChannelDevelopment} {
		for _, method := range []string{"install.sh", "install.ps1"} {
			data := "{\n  \"schema\": 1,\n  \"method\": \"" + method + "\",\n  \"channel\": \"" + legacy + "\",\n" +
				"  \"version\": \"0.30.0\",\n  \"repo\": \"elvisgastelum/agent-config\",\n" +
				"  \"asset\": \"agent-config_0.30.0_linux_amd64.tar.gz\",\n  \"sha256\": \"" + strings.Repeat("ab", 32) + "\",\n" +
				"  \"signature\": \"cosign\",\n  \"installed_at\": \"2026-01-01T00:00:00Z\"\n}\n"
			r, err := ReadReceipt(writeReceiptFile(t, data))
			if err != nil {
				t.Fatalf("%s %s: %v", method, legacy, err)
			}
			if r.Channel != legacy || r.ChannelName != want || r.Line != version.LineMain || r.Method != method || r.Version != "0.30.0" {
				t.Errorf("%s %s: got %+v", method, legacy, r)
			}
		}
	}
}

func TestReceiptPrefersChannelName(t *testing.T) {
	r, err := ReadReceipt(writeReceiptFile(t, `{"schema": 1, "method": "install.sh", "channel": "pre", "channel_name": "experimental", "line": "gueyp"}`))
	if err != nil {
		t.Fatal(err)
	}
	if r.ChannelName != ChannelExperimental || r.Line != version.LineGueyp || r.Channel != ChannelPre {
		t.Fatalf("got %+v", r)
	}
	r, err = ReadReceipt(writeReceiptFile(t, `{"schema": 1, "method": "install.sh", "channel": "pre", "channel_name": "pre"}`))
	if err != nil || r.ChannelName != ChannelDevelopment {
		t.Fatalf("channel_name pre: got %+v, %v", r, err)
	}
}

func TestReceiptRejects(t *testing.T) {
	for name, tc := range map[string]struct{ data, want string }{
		"unknown channel":      {`{"schema": 1, "channel": "development"}`, `unknown channel "development"`},
		"missing channel":      {`{"schema": 1, "channel_name": "stable"}`, `unknown channel ""`},
		"unknown channel_name": {`{"schema": 1, "channel": "pre", "channel_name": "beta"}`, `unknown channel "beta"`},
		"unknown line":         {`{"schema": 1, "channel": "stable", "line": "next"}`, `unknown release line "next"`},
		"schema 2":             {`{"schema": 2, "channel": "stable"}`, `unsupported receipt schema 2`},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := ReadReceipt(writeReceiptFile(t, tc.data))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
		})
	}
}

// --pre is the alias of --channel development: both reach Options.Channel as
// pre or development and must write byte-identical receipts.
func TestPreAndDevelopmentWriteTheSameReceipt(t *testing.T) {
	skipWindows(t)
	url := newWorld(t, spec("0.30.0"), spec("0.31.0-dev.1"))
	var receipts []string
	for _, channel := range []string{ChannelPre, ChannelDevelopment} {
		in := newInstall(t, "0.30.0", ChannelStable)
		o := in.options(url)
		o.Channel = channel
		o.now = func() time.Time { return time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC) }
		c := CheckForUpdate(context.Background(), o)
		if c.Channel != ChannelDevelopment {
			t.Fatalf("%s: check channel %q", channel, c.Channel)
		}
		res := Run(context.Background(), c, o)
		if res.Err != nil || !res.Updated || res.Channel != ChannelDevelopment {
			t.Fatalf("%s: run = %+v", channel, res)
		}
		receipts = append(receipts, readFile(t, in.receipt))
	}
	if receipts[0] != receipts[1] {
		t.Fatalf("--pre receipt:\n%s\n--channel development receipt:\n%s", receipts[0], receipts[1])
	}
	for _, want := range []string{`"channel": "pre"`, `"channel_name": "development"`, `"line": "main"`} {
		if !strings.Contains(receipts[0], want) {
			t.Errorf("receipt lacks %s:\n%s", want, receipts[0])
		}
	}
}

// A switch to experimental writes pre for older binaries and experimental in
// channel_name; switching back to stable rewrites both.
func TestChannelSwitchToExperimental(t *testing.T) {
	url := newWorld(t, spec("0.30.0"), nil)
	in := newInstall(t, "0.30.0", ChannelStable)
	o := in.options(url)
	o.Channel = ChannelExperimental
	c := CheckForUpdate(context.Background(), o)
	if c.Channel != ChannelExperimental || !c.ChannelChanged {
		t.Fatalf("check = %+v", c)
	}
	if res := Run(context.Background(), c, o); res.Err != nil || res.Channel != ChannelExperimental {
		t.Fatalf("run = %+v", res)
	}
	data := readFile(t, in.receipt)
	if old := readOld(t, []byte(data)); old.Channel != ChannelPre {
		t.Fatalf("old parser channel %q", old.Channel)
	}
	r, err := ReadReceipt(in.receipt)
	if err != nil || r.ChannelName != ChannelExperimental || r.Line != version.LineMain {
		t.Fatalf("receipt = %+v, %v", r, err)
	}
	o.Channel = ChannelStable
	c = CheckForUpdate(context.Background(), o)
	if res := Run(context.Background(), c, o); res.Err != nil || res.Channel != ChannelStable {
		t.Fatalf("run back = %+v", res)
	}
	r, err = ReadReceipt(in.receipt)
	if err != nil || r.Channel != ChannelStable || r.ChannelName != ChannelStable {
		t.Fatalf("receipt = %+v, %v", r, err)
	}
}

func TestUnknownChannelOption(t *testing.T) {
	in := newInstall(t, "0.30.0", ChannelStable)
	o := in.options("http://127.0.0.1:1")
	o.Channel = "beta"
	c := CheckForUpdate(context.Background(), o)
	if c.Updatable || !strings.Contains(c.Reason, `unknown channel "beta"`) {
		t.Fatalf("check = %+v", c)
	}
}
