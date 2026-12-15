package main

import (
	"crypto/sha256"
	"encoding/hex"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"text/template"

	"displacer.sh/displacer/internal/version"
)

// brewFormula installs the CLI alone: a signed binary per platform, and the
// marker that tells an agent running it that Homebrew updates it
// (selfupdate.ManagedBy). It and the cask both install `displacer`, so each
// refuses the other.
var brewFormula = template.Must(template.New("formula").Parse(`# Written by displacer's release (cmd/release brew). Edit the template, not this.
class Displacer < Formula
  desc "Run Compose services here or on your servers at stable addresses"
  homepage "https://displacer.sh/"
  version "{{.Version}}"

  on_macos do
    on_arm do
      url "{{.URL}}/displacer-{{.Version}}-darwin-arm64"
      sha256 "{{index .Sums "darwin-arm64"}}"
    end
    on_intel do
      url "{{.URL}}/displacer-{{.Version}}-darwin-amd64"
      sha256 "{{index .Sums "darwin-amd64"}}"
    end
  end

  on_linux do
    on_arm do
      url "{{.URL}}/displacer-{{.Version}}-linux-arm64"
      sha256 "{{index .Sums "linux-arm64"}}"
    end
    on_intel do
      url "{{.URL}}/displacer-{{.Version}}-linux-amd64"
      sha256 "{{index .Sums "linux-amd64"}}"
    end
  end

  conflicts_with cask: "displacer", because: "the app puts its own displacer on PATH"

  def install
    bin.install Dir["displacer-*"].first => "displacer"
    (share/"displacer/managed-by").write "homebrew\n"
  end

  test do
    assert_match version.to_s, shell_output("#{bin}/displacer version")
  end
end
`))

// brewCask installs the app and links the CLI it carries onto PATH, so the
// daemon, the app and the shell's displacer are one build. Sparkle updates
// the app (and with it that CLI), so Homebrew leaves it be.
var brewCask = template.Must(template.New("cask").Parse(`# Written by displacer's release (cmd/release brew). Edit the template, not this.
cask "displacer" do
  version "{{.Version}}"
  sha256 "{{.AppSum}}"

  url "{{.URL}}/Displacer-{{.Version}}.zip"
  name "Displacer"
  desc "Run Compose services here or on your servers at stable addresses"
  homepage "https://displacer.sh/"

  auto_updates true
  conflicts_with formula: "displacer"
  depends_on macos: :sequoia

  app "Displacer.app"
  binary "#{appdir}/Displacer.app/Contents/Helpers/displacer"

  uninstall quit: "io.displacer.app"

  # The app's own files only: ~/.config/displacer holds the team's keys,
  # which outlive the app.
  zap trash: [
    "~/Library/Caches/io.displacer.app",
    "~/Library/HTTPStorages/io.displacer.app",
    "~/Library/Preferences/io.displacer.app.plist",
  ]
end
`))

// brew writes Formula/displacer.rb and Casks/displacer.rb for a release in
// dist, for the tap's checkout to copy in.
func brew(args []string) error {
	fs := flag.NewFlagSet("brew", flag.ExitOnError)
	ver := fs.String("version", "", "the release's version (X.Y.Z)")
	url := fs.String("url", "", "where the release's files are published (RELEASE_URL)")
	dist := fs.String("dist", "", "the release's directory: its binaries and Displacer-VERSION.zip")
	out := fs.String("out", "", "the directory to write Formula/ and Casks/ in")
	_ = fs.Parse(args)
	if !version.IsRelease(*ver) {
		return fmt.Errorf("%q isn't a release version: a tap carries X.Y.Z only", *ver)
	}
	if *url == "" || *dist == "" || *out == "" {
		return fmt.Errorf("want -url, -dist and -out")
	}
	data := struct {
		Version, URL, AppSum string
		Sums                 map[string]string
	}{Version: *ver, URL: strings.TrimSuffix(*url, "/"), Sums: map[string]string{}}
	for _, p := range []string{"darwin-arm64", "darwin-amd64", "linux-arm64", "linux-amd64"} {
		sum, err := sha256File(filepath.Join(*dist, "displacer-"+*ver+"-"+p))
		if err != nil {
			return err
		}
		data.Sums[p] = sum
	}
	var err error
	if data.AppSum, err = sha256File(filepath.Join(*dist, "Displacer-"+*ver+".zip")); err != nil {
		return err
	}
	if err := writeTemplate(filepath.Join(*out, "Formula", "displacer.rb"), brewFormula, data); err != nil {
		return err
	}
	return writeTemplate(filepath.Join(*out, "Casks", "displacer.rb"), brewCask, data)
}

func writeTemplate(path string, t *template.Template, data any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	if err := t.Execute(f, data); err != nil {
		_ = f.Close()
		return err
	}
	fmt.Println("wrote", path)
	return f.Close()
}

func sha256File(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
