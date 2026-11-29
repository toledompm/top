// SPDX-License-Identifier: MIT

package reconcile

import (
	"strings"
	"testing"

	"github.com/toledompm/top/internal/domain"
)

// The readiness gate's revision vocabulary under ADR-0017 (docker tags
// only): the observed deploy identity is dokku's deploy-source image
// reference and NOTHING else — no git sha, no fingerprint key. The
// reference is comparable only when pinned (tag or digest); mutable
// (implicit-latest) specs are not comparable and always pass.
func TestRevisionOKImageReferenceGate(t *testing.T) {
	t.Parallel()
	svc := domain.Service{
		Ref:    domain.Ref("observability", "cadvisor"),
		Source: domain.Source{Image: "ghcr.io/google/cadvisor", Tag: "v0.60.6"},
	}

	if err := revisionOK(svc, domain.ObservedState{Deployed: true, Running: true, Image: "ghcr.io/google/cadvisor:v0.60.6"}); err != nil {
		t.Fatalf("matching deploy must pass: %v", err)
	}
	if err := revisionOK(svc, domain.ObservedState{Deployed: true, Running: true, Image: "ghcr.io/google/cadvisor:v0.59.0"}); err == nil || !strings.Contains(err.Error(), "not yet") {
		t.Fatalf("mismatched deploy must fail with the not-yet error, got %v", err)
	}

	// No image fact (a pre-ADR-0017 tar-sourced app, or a not-yet-deployed
	// app): the conversion deploy has not landed — the gate fails, and
	// the reconcile's NEXT apply is the git:from-image conversion.
	if err := revisionOK(svc, domain.ObservedState{Deployed: true, Running: true, EnvKeys: []string{"TZ", "TOP_ARCHIVE_SHA256"}}); err == nil {
		t.Fatal("image-less state must fail the gate — no fingerprint waiver exists")
	}

	// Digest-pinned reference compares the full ref.
	digest := svc
	digest.Source.Tag = ""
	digest.Source.Digest = "sha256:" + strings.Repeat("ab", 32)
	if err := revisionOK(digest, domain.ObservedState{Deployed: true, Running: true, Image: "ghcr.io/google/cadvisor@sha256:" + strings.Repeat("ab", 32)}); err != nil {
		t.Fatalf("digest ref must pass: %v", err)
	}

	// Mutable-tag specs are not comparable regardless (wantRevisionImage
	// returns "" ⇒ pass) — unchanged contract behavior.
	mutable := svc
	mutable.Source.Tag = ""
	if err := revisionOK(mutable, domain.ObservedState{}); err != nil {
		t.Fatalf("mutable reference is not comparable: %v", err)
	}
}
