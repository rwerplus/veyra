package storage

import (
	"context"
	"testing"
)

func TestRefreshSubscriptionPreservesPolicyMember(t *testing.T) {
	ctx := context.Background()
	repo, err := Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()
	group, err := repo.GetGroup(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	prev, err := repo.CreateProfile(ctx, &Profile{GroupID: group.ID, Name: "Old name", Protocol: "socks", CoreType: "singbox", Address: "example.net", Port: 1080, ConfigJSON: `{"username":"test","raw_uri":"old"}`})
	if err != nil {
		t.Fatal(err)
	}
	incoming := []*Profile{{Name: "New name", Protocol: "socks", CoreType: "singbox", Address: "example.net", Port: 1080, ConfigJSON: `{"username":"test","raw_uri":"new"}`}}
	protected := map[int64]bool{prev.ID: true}
	if _, err = repo.RefreshSubscription(ctx, *group, incoming, protected); err != nil {
		t.Fatal(err)
	}
	got, err := repo.GetProfile(ctx, prev.ID)
	if err != nil || got.Name != "New name" {
		t.Fatalf("identity not preserved: %+v %v", got, err)
	}
	incoming[0].Address = "different.example.net"
	if _, err = repo.RefreshSubscription(ctx, *group, incoming, protected); err == nil {
		t.Fatal("referenced node was silently replaced")
	}
	got, err = repo.GetProfile(ctx, prev.ID)
	if err != nil || got.Address != "example.net" {
		t.Fatal("failed refresh changed old inventory")
	}
}
