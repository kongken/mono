package e2e_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/kongken/mono/internal/tripmap/config"
	bfftripmapv1 "github.com/kongken/mono/pkg/proto/bff/tripmap/v1"
	bfftripmapv1connect "github.com/kongken/mono/pkg/proto/bff/tripmap/v1/bfftripmapv1connect"
)

func TestSharePublishAndPublicPageViaBFFChain(t *testing.T) {
	h := NewChainHarness(t, func(trip *config.AppConfig) {
		trip.Share = config.ShareConfig{
			PublicBaseURL: "https://trip.example.com/",
			AppIndexURL:   "https://trip.example.com/index.html",
		}
	})
	b := h.FreshBrowser()
	ctx := context.Background()
	if _, err := b.Register(ctx, "share_owner", "password1", "Owner"); err != nil {
		t.Fatal(err)
	}
	share := bfftripmapv1connect.NewShareServiceClient(b.HTTP, b.APIURL)
	getReq := connect.NewRequest(&bfftripmapv1.GetShareRequest{})
	b.withTripmapHeaders(getReq)
	got, err := share.GetShare(ctx, getReq)
	if err != nil || !got.Msg.GetEnabled() {
		t.Fatalf("get share: err=%v enabled=%v", err, got.Msg.GetEnabled())
	}
	prevReq := connect.NewRequest(&bfftripmapv1.PreviewShareRequest{Settings: &bfftripmapv1.ShareSettings{
		Visibility: "link",
	}})
	b.withTripmapHeaders(prevReq)
	prev, err := share.PreviewShare(ctx, prevReq)
	if err != nil {
		t.Fatal(err)
	}
	saveReq := connect.NewRequest(&bfftripmapv1.SaveShareRequest{
		MutationId: "pub-1", Settings: &bfftripmapv1.ShareSettings{Visibility: "link"},
		RefreshContent: true, PreviewRevision: prev.Msg.GetFootprintRevision(),
	})
	csrf := b.refreshCSRF(ctx)
	b.writeHeaders(saveReq, csrf, b.Origin)
	saved, err := share.SaveShare(ctx, saveReq)
	if err != nil || !saved.Msg.GetShare().GetPublished() || saved.Msg.GetShare().GetUrl() == "" {
		t.Fatalf("save share: err=%v published=%v url=%q", err, saved.Msg.GetShare().GetPublished(), saved.Msg.GetShare().GetUrl())
	}
	token := strings.TrimPrefix(saved.Msg.GetShare().GetUrl(), "https://trip.example.com/s/")
	anon := &http.Client{}
	page, err := anon.Get(h.BFFURL + "/s/" + token)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(page.Body)
	_ = page.Body.Close()
	if page.StatusCode != http.StatusOK || !strings.Contains(string(body), `property="og:title"`) {
		t.Fatalf("public page: %d %s", page.StatusCode, body)
	}
	data, err := anon.Get(h.BFFURL + "/api/share/" + token + "/data")
	if err != nil {
		t.Fatal(err)
	}
	dataBody, _ := io.ReadAll(data.Body)
	_ = data.Body.Close()
	if data.StatusCode != http.StatusOK || !strings.Contains(string(dataBody), `"v"`) {
		t.Fatalf("public data: %d %s", data.StatusCode, dataBody)
	}
	revReq := connect.NewRequest(&bfftripmapv1.RevokeShareRequest{MutationId: "rev-1"})
	csrf = b.refreshCSRF(ctx)
	b.writeHeaders(revReq, csrf, b.Origin)
	if _, err := share.RevokeShare(ctx, revReq); err != nil {
		t.Fatal(err)
	}
	gone, err := anon.Get(h.BFFURL + "/s/" + token)
	if err != nil {
		t.Fatal(err)
	}
	_ = gone.Body.Close()
	if gone.StatusCode != http.StatusNotFound {
		t.Fatalf("revoked link: %d", gone.StatusCode)
	}
}

// A public share page shows a photo through the BFF: the page's photo route validates the token and the
// handle with Tripmap and answers a no-store redirect to a short-lived signed address of the file service;
// the bytes never pass through Tripmap or the BFF, and a deleted photo or revoked link stops resolving at once.
func TestSharePublicPhotoRedirectsToASignedAddress(t *testing.T) {
	h := NewChainHarness(t, func(trip *config.AppConfig) {
		trip.Share = config.ShareConfig{PublicBaseURL: "https://trip.example.com/", AppIndexURL: "https://trip.example.com/index.html"}
	})
	ctx := context.Background()
	b := h.FreshBrowser()
	if _, err := b.Register(ctx, "share_photo", "password1", "Owner"); err != nil {
		t.Fatal(err)
	}
	seedCity(t, b, "330100", "杭州市")
	up := h.UploadPhoto(b, "330100", "", true)

	share := bfftripmapv1connect.NewShareServiceClient(b.HTTP, b.APIURL)
	settings := &bfftripmapv1.ShareSettings{Visibility: "link", ShowCities: true, ShowPhotos: true, PhotoIds: []string{up.MediaID}}
	prevReq := connect.NewRequest(&bfftripmapv1.PreviewShareRequest{Settings: settings})
	b.withTripmapHeaders(prevReq)
	prev, err := share.PreviewShare(ctx, prevReq)
	if err != nil {
		t.Fatal(err)
	}
	saveReq := connect.NewRequest(&bfftripmapv1.SaveShareRequest{
		MutationId: "pub-photo", Settings: settings, RefreshContent: true, PreviewRevision: prev.Msg.GetFootprintRevision(),
	})
	b.writeHeaders(saveReq, b.refreshCSRF(ctx), b.Origin)
	saved, err := share.SaveShare(ctx, saveReq)
	if err != nil || saved.Msg.GetShare().GetUrl() == "" {
		t.Fatalf("save share: %v", err)
	}
	token := strings.TrimPrefix(saved.Msg.GetShare().GetUrl(), "https://trip.example.com/s/")

	anon := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	get := func(path string) *http.Response {
		t.Helper()
		res, err := anon.Get(h.BFFURL + path)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.Copy(io.Discard, res.Body)
		_ = res.Body.Close()
		return res
	}
	dataRes, err := anon.Get(h.BFFURL + "/api/share/" + token + "/data")
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Cities []struct {
			Photos []struct {
				ID string `json:"id"`
			} `json:"photos"`
		} `json:"cities"`
	}
	err = json.NewDecoder(dataRes.Body).Decode(&doc)
	_ = dataRes.Body.Close()
	if err != nil || len(doc.Cities) != 1 || len(doc.Cities[0].Photos) != 1 {
		t.Fatalf("public data: %+v %v", doc, err)
	}
	handle := doc.Cities[0].Photos[0].ID
	if strings.Contains(handle, up.MediaID) || strings.Contains(handle, up.FileRef) {
		t.Fatalf("the public handle %q leaks an internal identifier", handle)
	}

	for _, size := range []string{"", "?size=thumb", "?size=full"} {
		res := get("/api/share/" + token + "/photos/" + handle + size)
		loc := res.Header.Get("Location")
		if res.StatusCode != http.StatusFound || loc == "" || res.Header.Get("Cache-Control") != "no-store" {
			t.Fatalf("photo%s: %d location %q cache %q", size, res.StatusCode, loc, res.Header.Get("Cache-Control"))
		}
		if body, status := h.FetchSigned(loc); status != 200 || len(body) == 0 {
			t.Fatalf("photo%s signed address: %d, %d bytes", size, status, len(body))
		}
	}
	for _, path := range []string{
		"/api/share/" + token + "/photos/ph_unknown",
		"/api/share/" + token + "/photos/" + handle + "?size=huge",
		"/api/share/not-a-token/photos/" + handle,
	} {
		if res := get(path); res.StatusCode != http.StatusNotFound {
			t.Errorf("%s: %d, want 404", path, res.StatusCode)
		}
	}

	// A deleted photo stops resolving at once, without waiting for a refresh of the share.
	if err = b.DeleteMedia(ctx, up.MediaID); err != nil {
		t.Fatal(err)
	}
	if res := get("/api/share/" + token + "/photos/" + handle); res.StatusCode != http.StatusNotFound {
		t.Fatalf("a deleted photo still resolves: %d", res.StatusCode)
	}
}
