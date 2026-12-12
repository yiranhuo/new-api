package service

import (
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// releaseFeedAtom is the subset of the GitHub atom feed the upgrade check needs.
type releaseFeedAtom struct {
	Entries []struct {
		Title string `xml:"title"`
		Link  struct {
			Href string `xml:"href,attr"`
		} `xml:"link"`
		Updated string `xml:"updated"`
	} `xml:"entry"`
}

// FetchLatestReleaseTag returns the newest published tag of the upgrade
// repository's release feed.
//
// The atom feed is used instead of the JSON API on purpose: the JSON API
// refuses unauthenticated callers after a handful of requests per hour, and an
// upgrade button that works until someone else in the office refreshes is worse
// than no button.
func FetchLatestReleaseTag() string {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	url := fmt.Sprintf("https://github.com/%s/releases.atom", UpgradeSigningRepo)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return ""
	}
	req.Header.Set("Accept", "application/atom+xml")
	client := &http.Client{Timeout: 20 * time.Second}
	if pooled := GetHttpClient(); pooled != nil && pooled.Transport != nil {
		client.Transport = pooled.Transport
	}
	resp, err := client.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return ""
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return ""
	}
	var feed releaseFeedAtom
	if err := xml.Unmarshal(body, &feed); err != nil || len(feed.Entries) == 0 {
		return ""
	}
	return strings.TrimSpace(feed.Entries[0].Title)
}
