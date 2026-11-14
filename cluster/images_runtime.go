package cluster

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"

	"github.com/intentd/tools/command"
)

// errImageNotFound reports that an image is not present in the local
// container runtime.
var errImageNotFound = errors.New("image not found locally")

// containerRuntime is the local container runtime: which binary holds the
// images, and how kind loads from it.
type containerRuntime int

const (
	runtimeUnknown containerRuntime = iota
	runtimeDocker
	runtimePodman
)

// String is the binary name, for messages and exec.
func (r containerRuntime) String() string {
	switch r {
	case runtimeDocker:
		return "docker"
	case runtimePodman:
		return "podman"
	}
	return "unknown"
}

// inspectArgs is the command that checks an image is present.
func (r containerRuntime) inspectArgs(image string) []string {
	return []string{"image", "inspect", image}
}

// saveArchive reports whether kind loads from this runtime through an image
// archive rather than `kind load docker-image`.
func (r containerRuntime) saveArchive() bool { return r == runtimePodman }

// detectRuntime returns the local container runtime, preferring Docker.
func detectRuntime() (containerRuntime, error) {
	if _, err := exec.LookPath("docker"); err == nil {
		return runtimeDocker, nil
	}
	if _, err := exec.LookPath("podman"); err == nil {
		return runtimePodman, nil
	}
	return runtimeUnknown, errors.New("neither docker nor podman is in PATH; one is needed to inspect and load images")
}

// pullImage pulls image into the local runtime, with its registry login.
func pullImage(ctx context.Context, rt containerRuntime, image string) error {
	return runtimeErr(command.Run(ctx, command.Args(rt.String(), "pull", image)))
}

// RemoteImageExists reports whether image's registry has it, reading its
// manifest without pulling it: for a cluster that pulls images itself, an
// early word that a name is wrong or unreachable from here. This machine's
// registry access may differ from the cluster's.
func RemoteImageExists(ctx context.Context, image string) error {
	rt, err := detectRuntime()
	if err != nil {
		return err
	}
	return runtimeErr(command.Run(ctx, command.Args(rt.String(), "manifest", "inspect", image)))
}

// runtimeErr is a runtime command's failure, with what it printed.
func runtimeErr(r command.Result, err error) error {
	if err == nil {
		err = r.Err()
	}
	if err == nil {
		return nil
	}
	if msg := strings.TrimSpace(r.Stderr); msg != "" {
		return errors.New(msg)
	}
	return err
}

func inspectImage(ctx context.Context, rt containerRuntime, image string) error {
	r, err := command.Run(ctx, command.Args(rt.String(), rt.inspectArgs(image)...))
	if err == nil {
		err = r.Err()
	}
	if err != nil {
		msg := strings.TrimSpace(r.Stderr)
		if msg == "" {
			msg = err.Error()
		}
		return fmt.Errorf("%w: %s\n  pull it:  %s pull %s\n  or build: %s build -t %s <context>",
			errImageNotFound, msg, rt, image, rt, image)
	}
	return nil
}
