package cmd

import (
	"bytes"
	"context"
	"fmt"

	"github.com/sigstore/sigstore-go/pkg/bundle"
	"github.com/sigstore/sigstore-go/pkg/root"
	"github.com/sigstore/sigstore-go/pkg/tuf"
	"github.com/sigstore/sigstore-go/pkg/verify"
	"github.com/theupdateframework/go-tuf/v2/metadata/fetcher"

	"github.com/dotenvcloud/cli/internal/constants"
)

const (
	releaseBundleName       = releaseChecksumsName + ".bundle"
	releaseOIDCIssuer       = "https://token.actions.githubusercontent.com"
	releaseWorkflowIdentity = "https://github.com/" + releaseRepo + "/.github/workflows/release.yml@refs/tags/"
)

var verifyChecksumsSignature = verifyChecksumsWithSigstore

func verifyChecksumsWithSigstore(ctx context.Context, checksums, bundleJSON []byte, tag string) error {
	trusted, err := fetchSigstoreTrustedRoot(ctx)
	if err != nil {
		return fmt.Errorf("failed to load the Sigstore trusted root: %w", err)
	}
	return verifyChecksumsBundle(trusted, checksums, bundleJSON, tag)
}

func fetchSigstoreTrustedRoot(ctx context.Context) (root.TrustedMaterial, error) {
	f := fetcher.NewDefaultFetcher()
	f.SetHTTPUserAgent(constants.UserAgent)
	f.SetHTTPClient(updateHTTPClient)

	client, err := tuf.New(tuf.DefaultOptions().WithContext(ctx).WithFetcher(f))
	if err != nil {
		return nil, err
	}
	trustedRootJSON, err := client.GetTarget("trusted_root.json")
	if err != nil {
		return nil, err
	}
	return root.NewTrustedRootFromJSON(trustedRootJSON)
}

func verifyChecksumsBundle(trusted root.TrustedMaterial, checksums, bundleJSON []byte, tag string) error {
	var b bundle.Bundle
	if err := b.UnmarshalJSON(bundleJSON); err != nil {
		return fmt.Errorf("invalid release signature bundle: %w", err)
	}

	verifier, err := verify.NewVerifier(trusted,
		verify.WithTransparencyLog(1),
		verify.WithObserverTimestamps(1),
		verify.WithSignedCertificateTimestamps(1),
	)
	if err != nil {
		return err
	}

	identity, err := verify.NewShortCertificateIdentity(releaseOIDCIssuer, "", releaseWorkflowIdentity+tag, "")
	if err != nil {
		return err
	}

	policy := verify.NewPolicy(verify.WithArtifact(bytes.NewReader(checksums)), verify.WithCertificateIdentity(identity))
	if _, err := verifier.Verify(&b, policy); err != nil {
		return fmt.Errorf("release signature verification failed: %w", err)
	}
	return nil
}
