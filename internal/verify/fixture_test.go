package verify

import (
	"encoding/base64"
	"encoding/hex"
	"testing"
	"time"

	"github.com/elvisgastelum/agent-config/internal/version"
	protobundle "github.com/sigstore/protobuf-specs/gen/pb-go/bundle/v1"
	protocommon "github.com/sigstore/protobuf-specs/gen/pb-go/common/v1"
	protorekor "github.com/sigstore/protobuf-specs/gen/pb-go/rekor/v1"
	"github.com/sigstore/sigstore-go/pkg/bundle"
	"github.com/sigstore/sigstore-go/pkg/testing/ca"
	"github.com/sigstore/sigstore-go/pkg/tlog"
)

// newSigstore returns a virtual Sigstore instance (test Fulcio CA, Rekor log,
// CT log and timestamp authority, all with fresh keys made in memory). It is
// also the trusted root that accepts its own bundles. Nothing is persisted, so
// no key material ever lands in the repository.
func newSigstore(t *testing.T) *ca.VirtualSigstore {
	t.Helper()
	vs, err := ca.NewVirtualSigstore()
	if err != nil {
		t.Fatalf("virtual sigstore: %v", err)
	}
	return vs
}

// signBundle signs artifact the way cosign v3 sign-blob does (a message
// signature by a short-lived certificate for identity and issuer, logged as a
// hashedrekord entry with an inclusion proof and promise, plus an RFC 3161
// timestamp) and returns the bundle as v0.3 JSON, the format of
// checksums.txt.sigstore.json.
func signBundle(t *testing.T, vs *ca.VirtualSigstore, identity, issuer string, artifact []byte) []byte {
	t.Helper()
	e, err := vs.SignAtTime(identity, issuer, artifact, time.Now())
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	vc, err := e.VerificationContent()
	if err != nil {
		t.Fatalf("verification content: %v", err)
	}
	sc, err := e.SignatureContent()
	if err != nil {
		t.Fatalf("signature content: %v", err)
	}
	ms, ok := sc.(*bundle.MessageSignature)
	if !ok {
		t.Fatalf("signature content is %T, want a message signature", sc)
	}
	entries, err := e.TlogEntries()
	if err != nil || len(entries) != 1 {
		t.Fatalf("tlog entries: %v (%d)", err, len(entries))
	}
	tle := logEntry(t, vs, entries[0])
	timestamps, err := e.Timestamps()
	if err != nil {
		t.Fatalf("timestamps: %v", err)
	}
	var rfc3161 []*protocommon.RFC3161SignedTimestamp
	for _, ts := range timestamps {
		rfc3161 = append(rfc3161, &protocommon.RFC3161SignedTimestamp{SignedTimestamp: ts})
	}

	pb := &protobundle.Bundle{
		MediaType: "application/vnd.dev.sigstore.bundle.v0.3+json",
		VerificationMaterial: &protobundle.VerificationMaterial{
			Content: &protobundle.VerificationMaterial_Certificate{
				Certificate: &protocommon.X509Certificate{RawBytes: vc.Certificate().Raw},
			},
			TlogEntries:               []*protorekor.TransparencyLogEntry{tle},
			TimestampVerificationData: &protobundle.TimestampVerificationData{Rfc3161Timestamps: rfc3161},
		},
		Content: &protobundle.Bundle_MessageSignature{
			MessageSignature: &protocommon.MessageSignature{
				MessageDigest: &protocommon.HashOutput{
					Algorithm: protocommon.HashAlgorithm_SHA2_256,
					Digest:    ms.Digest(),
				},
				Signature: ms.Signature(),
			},
		},
	}
	b, err := bundle.NewBundle(pb)
	if err != nil {
		t.Fatalf("new bundle: %v", err)
	}
	out, err := b.MarshalJSON()
	if err != nil {
		t.Fatalf("marshal bundle: %v", err)
	}
	return out
}

// logEntry completes the virtual Rekor entry into what a real v0.3 bundle
// carries: kind and version, the signed entry timestamp (inclusion promise)
// and an inclusion proof with a signed checkpoint.
func logEntry(t *testing.T, vs *ca.VirtualSigstore, entry *tlog.Entry) *protorekor.TransparencyLogEntry {
	t.Helper()
	tle := entry.TransparencyLogEntry()
	body := tle.CanonicalizedBody
	tle.KindVersion = &protorekor.KindVersion{Kind: "hashedrekord", Version: "0.0.1"}

	set, err := vs.RekorSignPayload(tlog.RekorPayload{
		Body:           base64.StdEncoding.EncodeToString(body),
		IntegratedTime: tle.IntegratedTime,
		LogIndex:       tle.LogIndex,
		LogID:          hex.EncodeToString(tle.LogId.KeyId),
	})
	if err != nil {
		t.Fatalf("sign entry timestamp: %v", err)
	}
	tle.InclusionPromise = &protorekor.InclusionPromise{SignedEntryTimestamp: set}

	proof, err := vs.GetInclusionProof(body)
	if err != nil {
		t.Fatalf("inclusion proof: %v", err)
	}
	rootHash, err := hex.DecodeString(*proof.RootHash)
	if err != nil {
		t.Fatalf("root hash: %v", err)
	}
	hashes := make([][]byte, len(proof.Hashes))
	for i, h := range proof.Hashes {
		if hashes[i], err = hex.DecodeString(h); err != nil {
			t.Fatalf("proof hash: %v", err)
		}
	}
	tle.InclusionProof = &protorekor.InclusionProof{
		LogIndex:   *proof.LogIndex,
		RootHash:   rootHash,
		TreeSize:   *proof.TreeSize,
		Hashes:     hashes,
		Checkpoint: &protorekor.Checkpoint{Envelope: *proof.Checkpoint},
	}
	return tle
}

func TestFixtureBundleVerifies(t *testing.T) {
	// Main-line fixtures: pin the main line (gueyp builds trust only the gueyp identity).
	setLine(t, version.LineMain)
	vs := newSigstore(t)
	checksums := []byte("0000000000000000000000000000000000000000000000000000000000000000  agent-config_1.0.0_linux_amd64.tar.gz\n")
	b := signBundle(t, vs, IdentityStable, Issuer, checksums)
	c, err := VerifyChecksums(checksums, b, Options{TrustedMaterial: vs, skipSCT: true})
	if err != nil {
		t.Fatalf("VerifyChecksums: %v", err)
	}
	if c.Identity() != IdentityStable {
		t.Fatalf("identity = %q", c.Identity())
	}
}

// lineRelease is a synthetic signed release: one archive, the checksums.txt
// listing it, and its Sigstore bundle signed in a virtual Sigstore.
type lineRelease struct {
	asset, archivePath string
	checksums, bundle  []byte
	opts               Options
}

// signedRelease writes a synthetic release whose checksums.txt is signed by
// identity, with Options that trust that virtual Sigstore.
func signedRelease(t *testing.T, identity string) lineRelease {
	t.Helper()
	vs := newSigstore(t)
	const asset = "agent-config_1.0.0_linux_amd64.tar.gz"
	archive := []byte("synthetic " + asset)
	checksums := []byte(sum(archive) + "  " + asset + "\n")
	return lineRelease{
		asset:       asset,
		archivePath: writeFile(t, asset, archive),
		checksums:   checksums,
		bundle:      signBundle(t, vs, identity, Issuer, checksums),
		opts:        opts(vs),
	}
}

// gueypSignedRelease is a synthetic gueyp-line release, signed by
// IdentityGueyp: a main-line build must reject it, a gueyp-line build accept
// it.
func gueypSignedRelease(t *testing.T) lineRelease {
	t.Helper()
	return signedRelease(t, IdentityGueyp)
}
