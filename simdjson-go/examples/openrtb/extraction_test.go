package main

import (
	"reflect"
	"testing"

	"github.com/soulteary/otterio-kits/simdjson-go"
)

func TestPopulateTagParamsExtractsVideoBid(t *testing.T) {
	got, err := populateTagParams(reqBody)
	if !simdjson.SupportedCPU() {
		if err == nil || got != nil {
			t.Fatal("parser must reject the bid on a CPU without its SIMD instruction set")
		}
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	defer ReleaseTagParams(got)
	checkTagParams(t, got, TagParams{
		ReqId: "banner1", ImpressionId: "imp1", PublisherId: "pub1", UserId: "user1",
		AppId: "app1", AppName: "fxnetworks.fxnow", AppStoreUrl: "https://channelstore.roku.com/en-ca/details/test1/fxnow",
		Width: "1920", Height: "1080", Ip: "68.2.243.20", DeviceType: 3, Carrier: "CenturyLink",
		DeviceUa: "Roku/DVP-9.30 (881.30E04400A)", DeviceId: "ifa1", OS: "other",
		Longitude: "-111.8645", Latitude: "40.9295", Country: "USA", City: "Centerville",
		State: "West Virginia", Metro: "770", Postal: "84014", Bcat: []string{"IAB26"},
		TimeMax: 300, BidFloor: 1.25,
	})
}

func TestPopulateTagParamsExtractsSiteBannerAndPrefersIPv6(t *testing.T) {
	input := []byte(`{
		"id":"site-bid",
		"imp":[{"id":"banner","banner":{"w":300,"h":250}},{"id":"later"}],
		"site":{"id":"s1","domain":"example.test","page":"https://example.test/page","ref":"https://example.test/ref","publisher":{"id":"p1"}},
		"device":{"ip":"192.0.2.1","ipv6":"2001:db8::1","make":"Example"}
	}`)
	got, err := populateTagParams(input)
	if !simdjson.SupportedCPU() {
		if err == nil || got != nil {
			t.Fatal("expected unsupported CPU error")
		}
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	defer ReleaseTagParams(got)
	checkTagParams(t, got, TagParams{
		ReqId: "site-bid", ImpressionId: "banner", SiteId: "s1", SiteDomain: "example.test",
		SiteUrl: "https://example.test/page", Referrer: "https://example.test/ref", PublisherId: "p1",
		Width: "300", Height: "250", Ip: "2001:db8::1", DeviceMake: "Example",
	})
}

func TestPopulateTagParamsIgnoresOptionalFieldsOfWrongShape(t *testing.T) {
	cases := []struct {
		name, input string
		want        TagParams
	}{
		{"collection types", `{"id":"still-valid","bcat":1,"imp":2,"user":3,"app":4,"site":5,"device":6}`, TagParams{ReqId: "still-valid"}},
		{"first impression type", `{"id":"first-only","imp":[true,{"id":"ignored"}]}`, TagParams{ReqId: "first-only"}},
		{"nested object types", `{"imp":[{"id":"i1","banner":1,"video":2}],"app":{"id":"a1","publisher":3},"site":{"id":"s1","publisher":4},"device":{"geo":5}}`, TagParams{ImpressionId: "i1", AppId: "a1", SiteId: "s1"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := populateTagParams([]byte(tc.input))
			if !simdjson.SupportedCPU() {
				if err == nil || got != nil {
					t.Fatal("expected unsupported CPU error")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			defer ReleaseTagParams(got)
			checkTagParams(t, got, tc.want)
		})
	}
}

func TestPopulateTagParamsRejectsInvalidJSON(t *testing.T) {
	if got, err := populateTagParams([]byte(`{"broken":`)); err == nil || got != nil {
		t.Fatalf("invalid bid returned (%+v, %v)", got, err)
	}
}

func TestTagParamsResetKeepsParserStorage(t *testing.T) {
	parsed := &simdjson.ParsedJson{}
	got := &TagParams{ReqId: "old", Ip: "192.0.2.9", Bcat: []string{"old"}, ParsedBid: parsed}
	got.Reset()
	if want := (&TagParams{ParsedBid: parsed}); !reflect.DeepEqual(got, want) {
		t.Fatalf("reset fields = %+v, want %+v", got, want)
	}
	if got.ParsedBid != parsed {
		t.Fatal("reset discarded the existing parser storage")
	}
}

func checkTagParams(t *testing.T, got *TagParams, want TagParams) {
	t.Helper()
	if got == nil || got.ParsedBid == nil {
		t.Fatal("missing parsed request")
	}
	fields := *got
	fields.ParsedBid = nil
	if !reflect.DeepEqual(fields, want) {
		t.Fatalf("extracted fields = %+v, want %+v", fields, want)
	}
}
