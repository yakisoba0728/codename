//go:build ignore

// Command publish-layout pushes the connector OCI layout built by connector-image to a registry, byte
// for byte, so the digests that the signing job signs are the digests the build job recorded.
//
// Run it as `go run scripts/release/publish-layout.go OCI_DIRECTORY REPOSITORY:TAG INDEX_DIGEST`.
// Credentials come from the Docker configuration (docker login).
package main

import (
	"fmt"
	"log"
	"os"

	"github.com/google/go-containerregistry/pkg/authn"
	"github.com/google/go-containerregistry/pkg/name"
	"github.com/google/go-containerregistry/pkg/v1/layout"
	"github.com/google/go-containerregistry/pkg/v1/remote"
)

func main() {
	log.SetFlags(0)
	if len(os.Args) != 4 {
		log.Fatal("usage: publish-layout OCI_DIRECTORY REPOSITORY:TAG INDEX_DIGEST")
	}
	if err := publish(os.Args[1], os.Args[2], os.Args[3]); err != nil {
		log.Fatal(err)
	}
}

func publish(directory, target, want string) error {
	ref, err := name.NewTag(target, name.StrictValidation)
	if err != nil {
		return err
	}
	index, err := layout.ImageIndexFromPath(directory)
	if err != nil {
		return err
	}
	digest, err := index.Digest()
	if err != nil {
		return err
	}
	if digest.String() != want {
		return fmt.Errorf("layout index digest %s differs from the recorded %s", digest, want)
	}
	if err := remote.WriteIndex(ref, index, remote.WithAuthFromKeychain(authn.DefaultKeychain)); err != nil {
		return err
	}
	fmt.Println(ref.Context().Digest(digest.String()))
	return nil
}
