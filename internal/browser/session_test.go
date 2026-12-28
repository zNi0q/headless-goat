package browser

import (
	"errors"
	"net/url"
	"testing"
	"time"

	"github.com/zNi0q/headless-goat/internal/testsite"
)

func TestNetErrors(t *testing.T) {
	srv := testsite.Site()
	defer srv.Close()
	base, _ := url.Parse(srv.URL)
	var ne NetError
	if err := NewSession(base, 5*time.Second).Visit("http://127.0.0.1:1/"); !errors.As(err, &ne) {
		t.Errorf("connection refused should be a NetError, got %v", err)
	}
	s := NewSession(base, 5*time.Second)
	s.Visit("/nope")
	if err := s.ExpectStatus(200); err == nil || errors.As(err, &ne) {
		t.Errorf("a 404 is a site bug, not a NetError: %v", err)
	}
	s.Visit("/")
	if err := s.ExpectAssetsOK(); err == nil || errors.As(err, &ne) {
		t.Errorf("a missing asset is a site bug: %v", err)
	}
	if err := brokenErr("assets", []Resource{{URL: "u", Err: errors.New("timeout")}}); !errors.As(err, &ne) {
		t.Errorf("only network failures should be a NetError: %v", err)
	}
}
