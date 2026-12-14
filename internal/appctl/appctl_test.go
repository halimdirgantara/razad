package appctl

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const testAppID = "0123456789abcdef0123456789abcdef"
const testDeploymentID = "fedcba9876543210fedcba9876543210"

func TestValidateRequestRejectsUnknownAndPaths(t *testing.T) {
	cases := []Request{
		{Method: "rm -rf", AppID: testAppID},
		{Method: MethodPrepare, AppID: "../escape"},
		{Method: MethodCreateRelease, AppID: testAppID, DeploymentID: "/tmp"},
		{Method: MethodStart, AppID: testAppID, DeploymentID: testDeploymentID, Command: ""},
		{Method: MethodRunBuild, AppID: testAppID, DeploymentID: testDeploymentID, Command: "x", TimeoutMS: 0},
		{Method: MethodPrepare, AppID: testAppID, Command: "/bin/sh"},
	}
	for _, req := range cases {
		if err := ValidateRequest(req); err == nil {
			t.Fatalf("request accepted: %+v", req)
		}
	}
}

func TestPathsDerivedFromRoot(t *testing.T) {
	p, err := NewPaths("/var/lib/razad")
	if err != nil {
		t.Fatal(err)
	}
	if got := p.source(testAppID); got != filepath.Join("/var/lib/razad/apps", testAppID, "source") {
		t.Fatalf("source = %s", got)
	}
	if got := p.logFile(testAppID); got != filepath.Join("/var/lib/razad/logs", testAppID, "output.log") {
		t.Fatalf("log = %s", got)
	}
	if got := p.release(testAppID, testDeploymentID); got != filepath.Join("/var/lib/razad/apps", testAppID, "releases", testDeploymentID) {
		t.Fatalf("release = %s", got)
	}
}

func TestClientServerRoundTrip(t *testing.T) {
	old := peerAllowedHook
	peerAllowedHook = func(net.Conn) bool { return true }
	defer func() { peerAllowedHook = old }()
	dir, err := os.MkdirTemp("/tmp", "appctl-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	socket := filepath.Join(dir, "appctl.sock")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	seen := make(chan Request, 1)
	go func() {
		_ = ServeUnix(ctx, socket, func(req Request) Response {
			seen <- req
			return Response{State: "ok"}
		})
	}()
	deadline := time.Now().Add(2 * time.Second)
	for {
		if _, err := os.Stat(socket); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("socket did not appear")
		}
		time.Sleep(10 * time.Millisecond)
	}

	client := NewClient(socket)
	resp, err := client.Call(context.Background(), Request{Method: MethodPrepare, AppID: testAppID})
	if err != nil {
		t.Fatalf("Call: %v", err)
	}
	if resp.State != "ok" {
		t.Fatalf("response = %+v", resp)
	}
	select {
	case req := <-seen:
		if req.AppID != testAppID {
			t.Fatalf("server saw %+v", req)
		}
	case <-time.After(time.Second):
		t.Fatal("server did not receive request")
	}
}

func TestValidateRequestRejectsDaemonSecretEnv(t *testing.T) {
	req := Request{Method: MethodCreateRelease, AppID: testAppID, DeploymentID: testDeploymentID, Env: map[string]string{"RAZAD_SECRET_KEY": "x"}}
	if err := ValidateRequest(req); err == nil || !strings.Contains(err.Error(), "env") {
		t.Fatalf("expected env rejection, got %v", err)
	}
}
