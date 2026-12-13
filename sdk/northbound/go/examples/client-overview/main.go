// Copyright (C) 2026 YIQISOFT
// SPDX-License-Identifier: Apache-2.0

// Example client-overview shows the M0 core of the northbound SDK:
// service-account authentication, a typed GET, error-code branching and
// page iteration. Run it against a live platform with
//
//	NL_BASE_URL=https://platform.example \
//	NL_TENANT=<tenant-uuid> \
//	NL_CLIENT_ID=sa_... \
//	NL_CLIENT_SECRET=... \
//	go run ./examples/client-overview
//
// The generated low-level operation layer (gen/) replaces the hand-written
// page struct once it lands; the Client, credential and iterator usage shown
// here stays the same.
package main

import (
	"context"
	"fmt"
	"log"
	"os"

	nlk "github.com/nereidai/nereidlink/sdk/northbound/go"
)

// device is the minimal projection of the devices collection this example
// reads. Full wire models arrive with the generated gen/ package.
type device struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// devicePage mirrors PaginationEnvelope for the devices collection.
type devicePage struct {
	Items      []device `json:"items"`
	Total      int64    `json:"total"`
	Page       int      `json:"page"`
	PageSize   int      `json:"page_size"`
	TotalPages int      `json:"total_pages"`
}

func main() {
	baseURL := os.Getenv("NL_BASE_URL")
	tenant := os.Getenv("NL_TENANT")

	client, err := nlk.NewClient(baseURL,
		nlk.WithTenant(tenant),
		nlk.WithCredentials(nlk.NewServiceAccountCredential(
			baseURL, os.Getenv("NL_CLIENT_ID"), os.Getenv("NL_CLIENT_SECRET"))),
	)
	if err != nil {
		log.Fatalf("create client: %v", err)
	}

	ctx := context.Background()
	iter := nlk.NewIterator(func(ctx context.Context, page, pageSize int) (nlk.Page[device], error) {
		var resp devicePage
		path := fmt.Sprintf("%s?page=%d&page_size=%d",
			client.TenantPath("devices"), page, pageSize)
		if err := client.Get(ctx, path, &resp); err != nil {
			if nlk.IsCode(err, "DEVICE_FORBIDDEN") {
				log.Fatalf("service account lacks device read permission: %v", err)
			}
			return nlk.Page[device]{}, err
		}
		return nlk.Page[device]{
			Items:      resp.Items,
			Total:      resp.Total,
			Page:       resp.Page,
			PageSize:   resp.PageSize,
			TotalPages: resp.TotalPages,
		}, nil
	}, 50)

	devices, err := iter.All(ctx)
	if err != nil {
		log.Fatalf("list devices: %v", err)
	}
	for _, d := range devices {
		fmt.Printf("%s\t%s\n", d.ID, d.Name)
	}
}
