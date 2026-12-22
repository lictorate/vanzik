package policywatch

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"lictorate.com/vanzik/v2/pkg/llmproxy"
	"lictorate.com/vanzik/v2/pkg/mcpgw"
	"lictorate.com/vanzik/v2/pkg/policy"
)

// scriptedProvider runs hooks at the points where a policy change can land
// while a consumer starts, and counts live subscriptions.
type scriptedProvider struct {
	*policy.StaticPolicyProvider
	beforeWatch func() // subscription not registered yet
	afterGet    func() // the snapshot has been read, the consumer has not got it
	getErr      error
	live        int
}

func (p *scriptedProvider) Watch(tenantID string, cb func(*policy.Policy)) (func(), error) {
	if p.beforeWatch != nil {
		p.beforeWatch()
	}
	stop, err := p.StaticPolicyProvider.Watch(tenantID, cb)
	if err != nil {
		return nil, err
	}
	p.live++
	return func() { p.live--; stop() }, nil
}

func (p *scriptedProvider) Get(tenantID string) (*policy.Policy, error) {
	pol, err := p.StaticPolicyProvider.Get(tenantID)
	if p.afterGet != nil {
		p.afterGet()
	}
	if p.getErr != nil {
		return nil, p.getErr
	}
	return pol, err
}

// scoped is a policy that maps the tool "t" to scope, which is what the
// gates use a policy for.
func scoped(scope string) *policy.Policy {
	return &policy.Policy{Version: "1", Name: scope,
		ToolScopeMap: []policy.ToolScopeMapping{{Pattern: "t", Scope: scope}, {Pattern: "up:t", Scope: scope}}}
}

// gates are the two real consumers, each with a way to see which policy is in
// force from the outside.
var gates = map[string]func(t *testing.T) (apply func(*policy.Policy), inForce func() string){
	"llm-proxy": func(t *testing.T) (func(*policy.Policy), func() string) {
		gate := llmproxy.NewHTTPPolicyClient(&llmproxy.Config{}, nil)
		return gate.SetPolicy, func() string { return gate.MapScope("t") }
	},
	"mcp-gateway": func(t *testing.T) (func(*policy.Policy), func() string) {
		var scope string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var req policy.ActionRequest
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Errorf("decode /v1/check body: %v", err)
			}
			scope = req.Scope // the second, mapped check is the last one
			_ = json.NewEncoder(w).Encode(policy.CheckResult{Decision: policy.Allow})
		}))
		t.Cleanup(srv.Close)
		gate := mcpgw.NewHTTPPolicyClient(&mcpgw.Config{GuardURL: srv.URL, PolicyMode: "strict", FailMode: "deny"}, nil)
		return gate.SetPolicy, func() string {
			if _, err := gate.Check(context.Background(), &mcpgw.ToolsCallRequest{FullName: "up:t"}); err != nil {
				t.Errorf("gate.Check: %v", err)
			}
			return scope
		}
	},
}

// TestFollow_ChangeDuringStartup: whichever side of the subscription and the
// read a change lands on, the gate ends up on the new policy.
func TestFollow_ChangeDuringStartup(t *testing.T) {
	for gate, build := range gates {
		for _, when := range []string{"no change", "before watch", "after get"} {
			t.Run(gate+"/"+when, func(t *testing.T) {
				p := &scriptedProvider{StaticPolicyProvider: policy.NewStaticPolicyProvider(scoped("shell"))}
				defer p.Close()
				change := func() { p.UpdatePolicy(scoped("filesystem")) }
				want := "filesystem"
				switch when {
				case "no change":
					want = "shell"
				case "before watch":
					p.beforeWatch = change
				case "after get":
					p.afterGet = change
				}
				apply, inForce := build(t)
				stop, err := Follow(p, policy.LocalTenantID, apply)
				if err != nil {
					t.Fatal(err)
				}
				if got := inForce(); got != want {
					t.Errorf("after startup the gate maps to %q, want %q", got, want)
				}

				p.UpdatePolicy(scoped("network"))
				if got := inForce(); got != "network" {
					t.Errorf("after a later edit the gate maps to %q, want %q", got, "network")
				}
				stop()
				p.UpdatePolicy(scoped("data"))
				if got := inForce(); got != "network" {
					t.Errorf("after stop the gate maps to %q, want %q", got, "network")
				}
			})
		}
	}
}

func TestFollow_FailureLeavesNoSubscription(t *testing.T) {
	broken := errors.New("store offline")
	p := &scriptedProvider{StaticPolicyProvider: policy.NewStaticPolicyProvider(scoped("shell")), getErr: broken}
	defer p.Close()
	calls := 0
	stop, err := Follow(p, policy.LocalTenantID, func(*policy.Policy) { calls++ })
	if !errors.Is(err, broken) || stop != nil {
		t.Fatalf("Follow = (stop set: %v, %v), want (nil, %v)", stop != nil, err, broken)
	}
	p.UpdatePolicy(scoped("filesystem"))
	if p.live != 0 || calls != 0 {
		t.Errorf("after a failed start: %d subscriptions, %d callbacks; want none", p.live, calls)
	}
}

// TestFollow_UnknownTenant: a tenant the provider does not serve is an error,
// never another tenant's policy.
func TestFollow_UnknownTenant(t *testing.T) {
	p := policy.NewStaticPolicyProvider(scoped("shell"))
	defer p.Close()
	_, err := Follow(p, "acme", func(pol *policy.Policy) { t.Errorf("received policy %q", pol.Name) })
	if !errors.Is(err, policy.ErrTenantNotFound) {
		t.Errorf("err = %v, want ErrTenantNotFound", err)
	}
}

// TestFollow_FileEditsDuringStartup edits a real policy file while consumers
// start, for the race detector and as an end-to-end check: each one must
// reach the last version written.
func TestFollow_FileEditsDuringStartup(t *testing.T) {
	path := filepath.Join(t.TempDir(), "policy.yaml")
	write := func(name string) {
		t.Helper()
		body := fmt.Sprintf("version: \"1\"\nname: %q\nrules: []\n", name)
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("v0")
	p, err := policy.NewFilePolicyProvider(path)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()

	const consumers, last = 16, "v20"
	var wg sync.WaitGroup
	for i := 0; i < consumers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			reached := make(chan struct{})
			var once sync.Once
			stop, err := Follow(p, policy.LocalTenantID, func(pol *policy.Policy) {
				if pol.Name == last {
					once.Do(func() { close(reached) })
				}
			})
			if err != nil {
				t.Errorf("Follow: %v", err)
				return
			}
			defer stop()
			select {
			case <-reached:
			case <-time.After(10 * time.Second):
				t.Errorf("a consumer never received %s", last)
			}
		}()
	}
	for i := 1; i <= 20; i++ {
		write(fmt.Sprintf("v%d", i))
	}
	wg.Wait()
}
