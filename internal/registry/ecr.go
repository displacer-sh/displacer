package registry

import (
	"context"
	"encoding/base64"
	"errors"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/ecr"
	"github.com/google/go-containerregistry/pkg/authn"
)

// Amazon ECR has no lasting passwords: GetAuthorizationToken gives one
// that ends after 12 hours. An ECR login holds no AWS secret at all. Each
// machine asks ECR for a password with the AWS credentials it already has,
// found the way the AWS CLI finds them: an EC2 instance role, EKS Pod
// Identity or IRSA, an ECS task role, or whatever its operator set up
// there (environment, shared config, SSO, IAM Roles Anywhere). Displacer
// never stores, seals or moves an AWS credential. The password stays in
// memory and is replaced before it ends. What a machine can pull is what
// its own role allows.

// AuthAWS is an ECR login's AUTH value: pull with the machine's own AWS
// credentials.
const AuthAWS = "aws"

// ecrHost is an ECR registry's host: account, then region.
var ecrHost = regexp.MustCompile(`^[0-9]{12}\.dkr\.ecr(?:-fips)?\.([a-z0-9-]+)\.amazonaws\.com(?:\.cn)?$`)

// ECRRegion is the AWS region of an ECR registry host or prefix
// ("123456789012.dkr.ecr.us-east-1.amazonaws.com/team"), and whether it
// is one.
func ECRRegion(prefix string) (string, bool) {
	host, _, _ := strings.Cut(prefix, "/")
	m := ecrHost.FindStringSubmatch(host)
	if m == nil {
		return "", false
	}
	return m[1], true
}

// ecrEarly is how long before an ECR password ends the machine gets a new
// one, so a pull that starts just before never carries a dead one.
const ecrEarly = time.Hour

// ecrRetry is how long a failure to get a password stands before the
// machine asks again. Every pull opens every login, so a machine without
// credentials, or an unreachable AWS, mustn't slow each one down.
const ecrRetry = time.Minute

// ecrWait is the most asking AWS for a password may take.
const ecrWait = 15 * time.Second

// ECR gets ECR passwords with this machine's own AWS credentials and
// keeps each until shortly before it ends. Its methods are safe for
// concurrent use.
type ECR struct {
	mu    sync.Mutex
	cache map[string]ecrPassword // by region
	// fetch asks AWS for a password in a region; replaced in tests.
	fetch func(ctx context.Context, region string) (user, password string, expires time.Time, err error)
	now   func() time.Time
}

type ecrPassword struct {
	user, password string
	expires        time.Time
	err            error // a failure, which stands until expires
}

// NewECR makes an ECR that asks AWS.
func NewECR() *ECR { return NewECRWith(fetchECR) }

// NewECRWith makes an ECR that gets passwords from fetch, for tests.
func NewECRWith(fetch func(ctx context.Context, region string) (user, password string, expires time.Time, err error)) *ECR {
	return &ECR{cache: map[string]ecrPassword{}, fetch: fetch, now: time.Now}
}

// Login fills in tl's login with a current ECR password, when tl pulls
// with the machine's AWS credentials; any other login comes back as it is.
func (e *ECR) Login(ctx context.Context, tl TeamLogin) (TeamLogin, error) {
	if tl.ECRRegion == "" {
		return tl, nil
	}
	region := tl.ECRRegion
	e.mu.Lock()
	p, ok := e.cache[region]
	e.mu.Unlock()
	now := e.now()
	stale := !ok || (p.err == nil && now.After(p.expires.Add(-ecrEarly))) || (p.err != nil && now.After(p.expires))
	if stale {
		fctx, cancel := context.WithTimeout(ctx, ecrWait)
		user, pw, exp, err := e.fetch(fctx, region)
		cancel()
		p = ecrPassword{user: user, password: pw, expires: exp}
		if err != nil {
			p = ecrPassword{expires: now.Add(ecrRetry), err: err}
		}
		e.mu.Lock()
		e.cache[region] = p
		e.mu.Unlock()
	}
	if p.err != nil {
		return tl, p.err
	}
	tl.Login.Auth = authn.AuthConfig{Username: p.user, Password: p.password}
	return tl, nil
}

// NoAWSCredentials is a machine with no AWS credentials to ask ECR with.
// It says what to do; Cause is the SDK's account, for the agent's log.
type NoAWSCredentials struct{ Cause error }

func (e NoAWSCredentials) Error() string {
	return "this machine has no AWS credentials: give it an IAM role that may pull " +
		"(an EC2 instance profile, EKS Pod Identity or IRSA, an ECS task role), or IAM Roles Anywhere off AWS"
}

func (e NoAWSCredentials) Unwrap() error { return e.Cause }

// fetchECR asks ECR in region for a password with this machine's AWS
// credentials.
func fetchECR(ctx context.Context, region string) (string, string, time.Time, error) {
	cfg, err := config.LoadDefaultConfig(ctx, config.WithRegion(region))
	if err != nil {
		return "", "", time.Time{}, err
	}
	if _, err := cfg.Credentials.Retrieve(ctx); err != nil {
		return "", "", time.Time{}, NoAWSCredentials{Cause: err}
	}
	out, err := ecr.NewFromConfig(cfg).GetAuthorizationToken(ctx, &ecr.GetAuthorizationTokenInput{})
	if err != nil {
		return "", "", time.Time{}, err
	}
	if len(out.AuthorizationData) == 0 || out.AuthorizationData[0].AuthorizationToken == nil {
		return "", "", time.Time{}, errors.New("AWS sent no authorization token")
	}
	d := out.AuthorizationData[0]
	b, err := base64.StdEncoding.DecodeString(*d.AuthorizationToken)
	if err != nil {
		return "", "", time.Time{}, errors.New("AWS sent an authorization token that isn't base64")
	}
	user, pw, ok := strings.Cut(string(b), ":")
	if !ok {
		return "", "", time.Time{}, errors.New("AWS sent an authorization token without a user name")
	}
	exp := time.Now().Add(12 * time.Hour)
	if d.ExpiresAt != nil {
		exp = *d.ExpiresAt
	}
	return user, pw, exp, nil
}
