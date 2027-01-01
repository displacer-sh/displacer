package main

import (
	"bufio"
	"context"
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

// notaryAPI is Apple's notary service, which notarytool talks to as well.
const notaryAPI = "https://appstoreconnect.apple.com/notary/v2/submissions/"

// notaryWait waits for Apple's answer on the binaries macos/notarize.sh
// submitted. It needs no Mac, unlike macos/notary-status.sh, so a release
// can wait somewhere cheaper.
func notaryWait(args []string) error {
	fs := flag.NewFlagSet("notary-wait", flag.ExitOnError)
	keyPath := fs.String("key", "", "the App Store Connect API key (AuthKey.p8)")
	keyID := fs.String("key-id", "", "the API key's ID")
	issuer := fs.String("issuer", "", "the API key's issuer")
	timeout := fs.Duration("timeout", time.Hour, "how long to wait for every answer")
	_ = fs.Parse(args)
	if fs.NArg() != 1 || *keyPath == "" || *keyID == "" || *issuer == "" {
		return errors.New("want -key, -key-id, -issuer and the file of submissions")
	}
	subs, err := readSubmissions(fs.Arg(0))
	if err != nil {
		return err
	}
	b, err := os.ReadFile(*keyPath)
	if err != nil {
		return err
	}
	key, err := parseNotaryKey(b)
	if err != nil {
		return fmt.Errorf("%s: %w", *keyPath, err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()
	n := &notary{
		api: notaryAPI, key: key, keyID: *keyID, issuer: *issuer,
		http: &http.Client{Timeout: 30 * time.Second}, every: 30 * time.Second, out: os.Stdout,
	}
	return n.wait(ctx, subs)
}

// submission is one line of the file macos/notarize.sh writes: "NAME ID".
type submission struct{ name, id string }

func readSubmissions(path string) ([]submission, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	var subs []submission
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		switch len(fields) {
		case 0:
		case 2:
			subs = append(subs, submission{fields[0], fields[1]})
		default:
			return nil, fmt.Errorf("%s: %q: want NAME ID", path, sc.Text())
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	if len(subs) == 0 {
		return nil, fmt.Errorf("%s lists no submissions", path)
	}
	return subs, nil
}

func parseNotaryKey(b []byte) (*ecdsa.PrivateKey, error) {
	block, _ := pem.Decode(b)
	if block == nil {
		return nil, errors.New("not a PEM file")
	}
	k, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, err
	}
	key, ok := k.(*ecdsa.PrivateKey)
	if !ok || key.Curve.Params().BitSize != 256 {
		return nil, errors.New("not a P-256 key")
	}
	return key, nil
}

// notary asks Apple's notary service about submissions.
type notary struct {
	api           string
	key           *ecdsa.PrivateKey
	keyID, issuer string
	http          *http.Client
	every         time.Duration
	out           io.Writer
}

// errRefused is an answer that asking again won't change.
var errRefused = errors.New("refused")

// wait returns nil once Apple has accepted every submission, and an error
// as soon as it rejects one or ctx ends. A failed request is tried again.
func (n *notary) wait(ctx context.Context, subs []submission) error {
	for {
		var left []submission
		for _, s := range subs {
			status, err := n.status(ctx, s.id)
			switch {
			case errors.Is(err, errRefused):
				return fmt.Errorf("%s: %w", s.name, err)
			case err != nil:
				status = err.Error()
				left = append(left, s)
			case status == "In Progress":
				left = append(left, s)
			case status != "Accepted":
				return fmt.Errorf("%s: Apple's answer is %s, so this version needs a new release\n%s", s.name, status, n.log(ctx, s.id))
			}
			_, _ = fmt.Fprintf(n.out, "%s: %s\n", s.name, status)
		}
		if len(left) == 0 {
			return nil
		}
		subs = left
		select {
		case <-ctx.Done():
			return fmt.Errorf("no answer from Apple on %d of the binaries yet: run this again later", len(subs))
		case <-time.After(n.every):
		}
	}
}

// status is Apple's word for where a submission stands.
func (n *notary) status(ctx context.Context, id string) (string, error) {
	var r struct {
		Data struct {
			Attributes struct {
				Status string `json:"status"`
			} `json:"attributes"`
		} `json:"data"`
	}
	if err := n.get(ctx, n.api+url.PathEscape(id), &r); err != nil {
		return "", err
	}
	if r.Data.Attributes.Status == "" {
		return "", errors.New("an answer with no status")
	}
	return r.Data.Attributes.Status, nil
}

// log is Apple's log of a submission, or why there's none.
func (n *notary) log(ctx context.Context, id string) string {
	var r struct {
		Data struct {
			Attributes struct {
				URL string `json:"developerLogUrl"`
			} `json:"attributes"`
		} `json:"data"`
	}
	if err := n.get(ctx, n.api+url.PathEscape(id)+"/logs", &r); err != nil {
		return "no log: " + err.Error()
	}
	// The log's address is signed: it takes no token, and isn't printed.
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, r.Data.Attributes.URL, nil)
	if err != nil {
		return "no log: a bad address for it"
	}
	resp, err := n.http.Do(req)
	if err != nil {
		return "no log: couldn't download it"
	}
	defer func() { _ = resp.Body.Close() }()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil || resp.StatusCode != http.StatusOK {
		return "no log: " + resp.Status
	}
	return string(b)
}

func (n *notary) get(ctx context.Context, u string, into any) error {
	tok, err := n.token(time.Now())
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	resp, err := n.http.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	switch c := resp.StatusCode; {
	case c == http.StatusOK:
		return json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(into)
	case c >= 400 && c < 500 && c != http.StatusTooManyRequests && c != http.StatusRequestTimeout:
		return fmt.Errorf("%w: Apple answered %s", errRefused, resp.Status)
	default:
		return fmt.Errorf("apple answered %s", resp.Status)
	}
}

// token is the short-lived ES256 token App Store Connect's APIs take.
func (n *notary) token(now time.Time) (string, error) {
	head, err := json.Marshal(map[string]string{"alg": "ES256", "kid": n.keyID, "typ": "JWT"})
	if err != nil {
		return "", err
	}
	claims, err := json.Marshal(map[string]any{
		"iss": n.issuer, "iat": now.Unix(), "exp": now.Add(10 * time.Minute).Unix(), "aud": "appstoreconnect-v1",
	})
	if err != nil {
		return "", err
	}
	enc := base64.RawURLEncoding
	body := enc.EncodeToString(head) + "." + enc.EncodeToString(claims)
	sum := sha256.Sum256([]byte(body))
	r, s, err := ecdsa.Sign(rand.Reader, n.key, sum[:])
	if err != nil {
		return "", err
	}
	sig := make([]byte, 64)
	r.FillBytes(sig[:32])
	s.FillBytes(sig[32:])
	return body + "." + enc.EncodeToString(sig), nil
}
