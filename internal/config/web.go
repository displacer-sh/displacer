package config

import (
	"fmt"
	"net"
	"net/mail"
	"net/url"
)

// Web is the hosted control plane's web app, `displacer-server control
// --web`. It needs Control.DatabaseURL.
type Web struct {
	// Listen is the web app's HTTP address, such as 127.0.0.1:8080. Empty
	// serves no web app.
	Listen string `env:"DISPLACER_WEB_LISTEN"`
	// URL is where people reach it, such as https://cloud.displacer.sh:
	// sign-in links and OAuth redirects point there, and https turns on
	// Secure cookies and HSTS. Empty is http:// and Listen.
	URL string `env:"DISPLACER_WEB_URL"`
	// GitHubClientID and GitHubClientSecret are the GitHub OAuth app
	// people sign in with. Empty turns GitHub sign-in off.
	GitHubClientID     string `env:"DISPLACER_GITHUB_CLIENT_ID"`
	GitHubClientSecret string `env:"DISPLACER_GITHUB_CLIENT_SECRET"`
	// GoogleClientID and GoogleClientSecret are the Google OAuth client
	// people sign in with. Empty turns Google sign-in off.
	GoogleClientID     string `env:"DISPLACER_GOOGLE_CLIENT_ID"`
	GoogleClientSecret string `env:"DISPLACER_GOOGLE_CLIENT_SECRET"`
	// SMTPURL sends sign-in links: smtp://[user:pass@]host:port (STARTTLS
	// when the server offers it) or smtps://… (TLS). Empty or "log" logs
	// each link instead, for development.
	SMTPURL string `env:"DISPLACER_SMTP_URL"`
	// EmailFrom is the From address of the links.
	EmailFrom string `env:"DISPLACER_EMAIL_FROM" envDefault:"Displacer <signin@displacer.sh>"`
}

// validateWeb checks the web app's settings and the database URL.
func (c Config) validateWeb(p *problems) {
	if u := c.Control.DatabaseURL; u != "" {
		if pu, err := url.Parse(u); err != nil || (pu.Scheme != "postgres" && pu.Scheme != "postgresql") || pu.Host == "" {
			p.bad("DISPLACER_DATABASE_URL", "want postgres://user:pass@host:port/db")
		}
	}
	w := c.Web
	if w.Listen != "" {
		if _, _, err := net.SplitHostPort(w.Listen); err != nil {
			p.bad("DISPLACER_WEB_LISTEN", fmt.Sprintf("%q: want host:port, like 127.0.0.1:8080", w.Listen))
		}
	}
	if w.URL != "" {
		if u, err := url.Parse(w.URL); err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || (u.Path != "" && u.Path != "/") {
			p.bad("DISPLACER_WEB_URL", fmt.Sprintf("%q: want http(s)://host[:port], with no path", w.URL))
		}
	}
	if (w.GitHubClientID == "") != (w.GitHubClientSecret == "") {
		p.bad("DISPLACER_GITHUB_CLIENT_SECRET", "set both DISPLACER_GITHUB_CLIENT_ID and DISPLACER_GITHUB_CLIENT_SECRET, or neither")
	}
	if (w.GoogleClientID == "") != (w.GoogleClientSecret == "") {
		p.bad("DISPLACER_GOOGLE_CLIENT_SECRET", "set both DISPLACER_GOOGLE_CLIENT_ID and DISPLACER_GOOGLE_CLIENT_SECRET, or neither")
	}
	if s := w.SMTPURL; s != "" && s != "log" {
		if u, err := url.Parse(s); err != nil || (u.Scheme != "smtp" && u.Scheme != "smtps") || u.Hostname() == "" {
			p.bad("DISPLACER_SMTP_URL", "want smtp://[user:pass@]host:port, smtps://… or log")
		}
	}
	if _, err := mail.ParseAddress(w.EmailFrom); err != nil {
		p.bad("DISPLACER_EMAIL_FROM", fmt.Sprintf("%q: want an address, like Displacer <signin@example.com>", w.EmailFrom))
	}
}
