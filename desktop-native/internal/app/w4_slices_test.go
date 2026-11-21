package app

import "testing"

func TestW4GroupSlices(t *testing.T) {
	at := func(name string) *cmpAtt { return &cmpAtt{name: name, mediaType: "image/jpeg", dataURL: "u/" + name} }
	got := w4GroupSlices([]*cmpAtt{at("a.png"), at("shot (1 of 2).jpg"), at("shot (2 of 2).jpg"), at("x (1 of 3).jpg"), at("x (2 of 3).jpg")})
	if len(got) != 4 {
		t.Fatalf("got %d chips", len(got))
	}
	if got[1].name != "shot" || len(got[1].slices) != 2 || got[1].slices[1].url != "u/shot (2 of 2).jpg" {
		t.Fatalf("grouped chip: %+v", got[1])
	}
	if got[2].slices != nil || got[3].slices != nil {
		t.Fatal("an incomplete run was grouped")
	}
	parts := cmpParts("", got[1:2])
	if len(parts) != 2 || parts[0].Filename != "shot (1 of 2).jpg" || parts[1].URL != "u/shot (2 of 2).jpg" {
		t.Fatalf("resend parts: %+v", parts)
	}
}
