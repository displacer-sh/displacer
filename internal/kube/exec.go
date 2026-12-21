package kube

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"slices"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/scheme"
	"k8s.io/client-go/tools/remotecommand"
	"k8s.io/utils/exec"
	"k8s.io/utils/ptr"

	"displacer.sh/displacer/internal/engine"
)

// pod returns the workload's current pod.
func (e *Engine) pod(ctx context.Context, id string) (*corev1.Pod, error) {
	o, err := e.find(ctx, id)
	if err != nil {
		return nil, err
	}
	pods, err := e.cs.CoreV1().Pods(o.ns).List(ctx, metav1.ListOptions{LabelSelector: labelWorkload + "=" + o.labels[labelWorkload]})
	if err != nil {
		return nil, err
	}
	p := current(pods.Items)
	if p == nil {
		return nil, fmt.Errorf("%s has no pod: %w", id, engine.ErrNotFound)
	}
	return p, nil
}

// Logs returns the last tail lines of the workload's pod's output.
func (e *Engine) Logs(ctx context.Context, id string, tail int) (string, error) {
	p, err := e.pod(ctx, id)
	if err != nil {
		return "", err
	}
	b, err := e.cs.CoreV1().Pods(p.Namespace).GetLogs(p.Name, &corev1.PodLogOptions{
		Container: mainContainer, TailLines: ptr.To(int64(tail))}).DoRaw(ctx)
	return string(b), err
}

// Exec runs cmd in the workload's pod and waits. env is set with env(1),
// since exec has no environment of its own.
func (e *Engine) Exec(ctx context.Context, id string, cmd, env []string) (engine.ExecResult, error) {
	var out, errOut bytes.Buffer
	err := e.exec(ctx, id, cmd, env, nil, &out, &errOut)
	res := engine.ExecResult{Stdout: out.String(), Stderr: errOut.String()}
	var ee exec.CodeExitError
	if errors.As(err, &ee) {
		res.ExitCode = ee.Code
		return res, nil
	}
	return res, err
}

// Attach runs a.Cmd in the workload's pod with its output streamed, and
// returns its exit status. A pod's exec has no working directory, so a.Dir
// is entered with sh, and a.TTY runs without a terminal. Env goes through
// env(1). Ending ctx stops the command with engine.StopRunScript, run in
// the pod's own container: a pod has no cheap way to share another
// container's processes, so an image without sh keeps the command running
// to its end.
func (e *Engine) Attach(ctx context.Context, id string, a engine.Attach, stdout, stderr io.Writer) (int, error) {
	cmd := a.Cmd
	if a.Dir != "" {
		cmd = append([]string{"sh", "-c", `cd "$0" && exec "$@"`, a.Dir}, cmd...)
	}
	tag := rand.Text()
	env := append(slices.Clone(a.Env), engine.RunTagVar+"="+tag)
	err := e.exec(ctx, id, cmd, env, nil, stdout, stderr)
	if ctx.Err() != nil {
		sctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), stopRunWait)
		defer cancel()
		if serr := e.exec(sctx, id, []string{"sh", "-c", engine.StopRunScript, "sh", tag}, nil, nil, io.Discard, io.Discard); serr != nil {
			return 0, fmt.Errorf("%w; and stopping the command: %w", ctx.Err(), serr)
		}
		return 0, ctx.Err()
	}
	var ee exec.CodeExitError
	if errors.As(err, &ee) {
		return ee.Code, nil
	}
	return 0, err
}

// ExecStream is Exec with stdin and stdout attached, stderr dropped.
func (e *Engine) ExecStream(ctx context.Context, id string, cmd, env []string, stdin io.Reader, stdout io.Writer) error {
	return e.exec(ctx, id, cmd, env, stdin, stdout, io.Discard)
}

// exec runs cmd in the workload's current pod, through env(1) when env is
// set.
func (e *Engine) exec(ctx context.Context, id string, cmd, env []string, stdin io.Reader, stdout, stderr io.Writer) error {
	if e.rest == nil {
		return fmt.Errorf("exec: %w", engine.ErrUnsupported)
	}
	p, err := e.pod(ctx, id)
	if err != nil {
		return err
	}
	if len(env) > 0 {
		cmd = append(append([]string{"env"}, env...), cmd...)
	}
	return e.execPod(ctx, p.Namespace, p.Name, cmd, stdin, stdout, stderr)
}

// execPod runs cmd in a pod's main container.
func (e *Engine) execPod(ctx context.Context, ns, pod string, cmd []string, stdin io.Reader, stdout, stderr io.Writer) error {
	return e.execIn(ctx, ns, pod, mainContainer, cmd, stdin, stdout, stderr)
}

// execIn runs cmd in one container of a pod.
func (e *Engine) execIn(ctx context.Context, ns, pod, container string, cmd []string, stdin io.Reader, stdout, stderr io.Writer) error {
	if e.rest == nil {
		return fmt.Errorf("exec: %w", engine.ErrUnsupported)
	}
	req := e.cs.CoreV1().RESTClient().Post().Resource("pods").Namespace(ns).Name(pod).
		SubResource("exec").VersionedParams(&corev1.PodExecOptions{
		Container: container, Command: cmd, Stdin: stdin != nil, Stdout: true, Stderr: true,
	}, scheme.ParameterCodec)
	x, err := remotecommand.NewWebSocketExecutor(e.rest, "GET", req.URL().String())
	if err != nil {
		return err
	}
	return x.StreamWithContext(ctx, remotecommand.StreamOptions{Stdin: stdin, Stdout: stdout, Stderr: stderr})
}

// stopRunWait bounds stopping a cancelled run: the exec, and the script's
// grace before SIGKILL.
const stopRunWait = 30 * time.Second
