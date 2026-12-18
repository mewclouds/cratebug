package nexus

import (
	"context"
	"errors"
	"testing"
)

func TestAllowAdultContent(t *testing.T) {
	adult := ModInfo{ModID: 1, ContainsAdultContent: true}
	plain := ModInfo{ModID: 2}
	on := Preferences{Adult: true}
	blocking := Preferences{Adult: true, IsBlockingContent: true}
	off := Preferences{Adult: false}

	if err := AllowAdultContent(plain, off, errors.New("prefs failed")); err != nil {
		t.Fatalf("plain mod blocked: %v", err)
	}
	if err := AllowAdultContent(adult, on, nil); err != nil {
		t.Fatalf("adult mod with adult on blocked: %v", err)
	}
	for _, tc := range []struct {
		name  string
		prefs Preferences
		err   error
	}{
		{"adult off", off, nil},
		{"content blocking", blocking, nil},
		{"prefs unreadable", on, errors.New("boom")},
		{"prefs missing", Preferences{}, nil},
	} {
		if err := AllowAdultContent(adult, tc.prefs, tc.err); !errors.Is(err, ErrAdultContentBlocked) {
			t.Errorf("%s: error = %v, want ErrAdultContentBlocked", tc.name, err)
		}
	}
}

func TestCheckAdultContentPassesPlainMod(t *testing.T) {
	server := newNexusTestServer(t)
	client := testClient(server, "k")
	err := client.CheckAdultContent(context.Background(), ModInfo{ModID: 12, ContainsAdultContent: false})
	if err != nil {
		t.Fatal(err)
	}
}
