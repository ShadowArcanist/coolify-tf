package main

import (
	"context"
	"flag"
	"log"

	"github.com/coollabsio/coolify-terraform/internal/provider"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
)

// Format the examples and generate the docs/ folder with tfplugindocs.
// tfplugindocs is pinned in tools/go.mod.
//go:generate terraform fmt -recursive ./examples/
//go:generate go tool -modfile=tools/go.mod tfplugindocs generate --provider-name coolify

// version is set by goreleaser at build time (-X main.version=...).
var version = "dev"

func main() {
	var debug bool

	flag.BoolVar(&debug, "debug", false, "set to true to run the provider with support for debuggers like delve")
	flag.Parse()

	opts := providerserver.ServeOpts{
		// The Registry address of the first releases, under the maintainer's namespace (decided
		// 2026-12-01, todo/11-release.md). It moves to coollabsio when the Coolify organization
		// publishes the provider.
		Address: "registry.terraform.io/shadowarcanist/coolify",
		Debug:   debug,
	}

	err := providerserver.Serve(context.Background(), provider.New(version), opts)
	if err != nil {
		log.Fatal(err.Error())
	}
}
