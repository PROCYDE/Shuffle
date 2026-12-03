// Integration tests for a highly available Shuffle: three backends, three
// workers, three orborus and three memcached share one OpenSearch, while
// replicas crash, freeze and restart under load.
//
//	cd procyde/integration && GOWORK=off go test -timeout 30m ./...
//
// The binaries are built from the workspace next to this repository. The
// Kubernetes services, the Kubernetes API, the apps and the OpenID provider
// are ./stub.
// HA_LOGS=<dir> keeps the logs of all containers. HA_APPS_REPEAT=1 lets the
// apps repeat a result after every failure, as a patched SDK does.
package integration

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/http/cookiejar"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/network"
	"github.com/testcontainers/testcontainers-go/wait"
)

const (
	apikey = "5f3b1d0e-8a52-4c1f-9a55-0c4ce0a6d1b7"
	// An execution a replica lost is picked up by the recovery scan, which runs
	// every five minutes and looks at executions older than five minutes.
	recovery = 11 * time.Minute
)

type cluster struct {
	containers map[string]testcontainers.Container
	backend    string // address of the backend service
	stub       string // address of the apps
	opensearch string
}

func image(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}

func build(t *testing.T, dir, output string) {
	t.Helper()
	cmd := exec.Command("go", "build", "-buildvcs=false", "-o", output, ".")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	if strings.HasSuffix(dir, "stub") {
		cmd.Env = append(cmd.Env, "GOWORK=off")
	} else {
		cmd.Env = append(cmd.Env, "GOWORK=")
	}
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build %s: %s\n%s", dir, err, out)
	}
}

// certificate writes the certificate of the Kubernetes API.
func certificate(t *testing.T, dir string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1), DNSNames: []string{"kubernetes"}, IsCA: true, BasicConstraintsValid: true,
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(24 * time.Hour),
	}
	cert, err := x509.CreateCertificate(rand.Reader, template, template, key.Public(), key)
	if err != nil {
		t.Fatal(err)
	}
	private, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string][]byte{
		"tls.crt": pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert}),
		"ca.crt":  pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert}),
		"tls.key": pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: private}),
		"token":   []byte("token"), "namespace": []byte("shuffle"),
	} {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func start(t *testing.T) *cluster {
	ctx := context.Background()
	here, _ := os.Getwd()
	workspace := filepath.Join(here, "..", "..", "..")
	dir := t.TempDir()
	var builds sync.WaitGroup
	for name, source := range map[string]string{
		"backend": filepath.Join(workspace, "shuffle/backend/go-app"),
		"worker":  filepath.Join(workspace, "shuffle/functions/onprem/worker"),
		"orborus": filepath.Join(workspace, "shuffle-orborus"),
		"stub":    filepath.Join(here, "stub"),
	} {
		builds.Go(func() { build(t, source, filepath.Join(dir, name)) })
	}
	builds.Wait()
	if t.Failed() {
		t.FailNow()
	}
	certificate(t, dir)

	net, err := network.New(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { net.Remove(context.Background()) })

	c := &cluster{containers: map[string]testcontainers.Container{}}
	var mu sync.Mutex
	run := func(name string, req testcontainers.ContainerRequest) testcontainers.Container {
		req.Networks = []string{net.Name}
		req.NetworkAliases = map[string][]string{net.Name: append(req.NetworkAliases["+"], name)}
		ctr, err := testcontainers.GenericContainer(ctx, testcontainers.GenericContainerRequest{ContainerRequest: req, Started: true})
		testcontainers.CleanupContainer(t, ctr)
		if err != nil {
			t.Errorf("start %s: %s", name, err)
			return nil
		}
		mu.Lock()
		c.containers[name] = ctr
		mu.Unlock()
		return ctr
	}
	program := func(name, binary string, env map[string]string, ports ...string) {
		env["TZ"] = "UTC"
		run(name, testcontainers.ContainerRequest{
			Image: image("BASE_IMAGE", "alpine:3.22"), Entrypoint: []string{"/bin/" + binary}, Env: env, ExposedPorts: ports,
			HostConfigModifier: func(config *container.HostConfig) {
				config.Binds = []string{
					filepath.Join(dir, binary) + ":/bin/" + binary + ":ro",
					dir + ":/var/run/secrets/kubernetes.io/serviceaccount:ro",
				}
			},
		})
	}
	replicas := func(name, port string) string {
		return fmt.Sprintf("%[1]s-0:%[2]s,%[1]s-1:%[2]s,%[1]s-2:%[2]s", name, port)
	}
	address := func(ctr testcontainers.Container, port string) string {
		if ctr == nil {
			t.FailNow()
		}
		endpoint, err := ctr.PortEndpoint(ctx, port, "http")
		if err != nil {
			t.Fatal(err)
		}
		return endpoint
	}

	var group sync.WaitGroup
	for i := range 3 {
		group.Go(func() {
			run(fmt.Sprintf("memcached-%d", i), testcontainers.ContainerRequest{
				Image: image("MEMCACHED_IMAGE", "memcached:1.6.45-alpine"), WaitingFor: wait.ForListeningPort("11211/tcp"), ExposedPorts: []string{"11211/tcp"},
			})
		})
	}
	var stub testcontainers.Container
	group.Go(func() {
		ctr := run("stub", testcontainers.ContainerRequest{
			Image: image("BASE_IMAGE", "alpine:3.22"), Entrypoint: []string{"/bin/stub"},
			Env:            map[string]string{"BACKENDS": replicas("backend", "5001"), "WORKERS": replicas("worker", "33333"), "APPS_REPEAT": os.Getenv("HA_APPS_REPEAT")},
			NetworkAliases: map[string][]string{"+": {"kubernetes", "shuffle-backend", "shuffle-workers", "shuffle-tools-1-2-0", "shuffle-subflow-1-0-0", "shuffle-subflow-1-1-0", "idp"}},
			ExposedPorts:   []string{"80/tcp", "5001/tcp"}, WaitingFor: wait.ForListeningPort("80/tcp"),
			HostConfigModifier: func(config *container.HostConfig) {
				config.Binds = []string{filepath.Join(dir, "stub") + ":/bin/stub:ro", dir + ":/certs:ro"}
			},
		})
		stub = ctr
	})
	var opensearch testcontainers.Container
	group.Go(func() {
		opensearch = run("opensearch", testcontainers.ContainerRequest{
			Image: image("OSINDEX_TEST_IMAGE", "opensearchproject/opensearch:3.7.0"), ExposedPorts: []string{"9200/tcp"},
			Env: map[string]string{
				"discovery.type": "single-node", "DISABLE_SECURITY_PLUGIN": "true", "DISABLE_INSTALL_DEMO_CONFIG": "true",
				"OPENSEARCH_JAVA_OPTS": "-Xms1g -Xmx1g", "bootstrap.memory_lock": "false",
			},
			WaitingFor: wait.ForHTTP("/_cluster/health?wait_for_status=yellow").WithPort("9200/tcp").WithStartupTimeout(3 * time.Minute),
		})
	})
	group.Wait()
	c.opensearch, c.stub, c.backend = address(opensearch, "9200/tcp"), address(stub, "80/tcp"), address(stub, "5001/tcp")

	memcached := replicas("memcached", "11211")
	for i := range 3 {
		group.Go(func() {
			program(fmt.Sprintf("backend-%d", i), "backend", map[string]string{
				"BACKEND_PORT": "5001", "BASE_URL": "http://shuffle-backend:5001", "ENVIRONMENT_NAME": "Shuffle", "ORG_ID": "Shuffle",
				"IS_KUBERNETES": "true", "RUNNING_MODE": "kubernetes", "KUBERNETES_SERVICE_HOST": "kubernetes", "KUBERNETES_SERVICE_PORT": "6443",
				"SHUFFLE_MEMCACHED": memcached, "SHUFFLE_CLOUDRUN_URL": "http://shuffle-backend:5001",
				"SHUFFLE_OPENSEARCH_URL": "http://opensearch:9200", "SHUFFLE_OPENSEARCH_USERNAME": "admin", "SHUFFLE_OPENSEARCH_PASSWORD": "admin",
				"SHUFFLE_OPENSEARCH_REPLICAS": "0", "SHUFFLE_OPENSEARCH_ALLOW_SINGLE_COPY": "true",
				"SHUFFLE_DEFAULT_USERNAME": "admin", "SHUFFLE_DEFAULT_PASSWORD": "ha-test-password", "SHUFFLE_DEFAULT_APIKEY": apikey,
				"SHUFFLE_APP_DOWNLOAD_LOCATION": "skip-download", "SHUFFLE_HEALTHCHECK_DISABLED": "true", "SHUFFLE_ENCRYPTION_MODIFIER": "ha-test",
				"SHUFFLE_REQUEST_LIMIT_PER_MINUTE": "0", "SHUFFLE_RERUN_SCHEDULE": "300",
			}, "5001/tcp")
		})
		group.Go(func() {
			program(fmt.Sprintf("worker-%d", i), "worker", map[string]string{
				"BASE_URL": "http://shuffle-backend:5001", "IS_KUBERNETES": "true", "KUBERNETES_NAMESPACE": "shuffle", "CLEANUP": "false",
				"KUBERNETES_SERVICE_HOST": "kubernetes", "KUBERNETES_SERVICE_PORT": "6443", "SHUFFLE_SWARM_CONFIG": "run",
				"SHUFFLE_MEMCACHED": memcached, "WORKER_HOSTNAME": "shuffle-workers", "SHUFFLE_APP_EXPOSED_PORT": "80",
			})
		})
		group.Go(func() {
			program(fmt.Sprintf("orborus-%d", i), "orborus", map[string]string{
				"BASE_URL": "http://shuffle-backend:5001", "ENVIRONMENT_NAME": "Shuffle", "ORG_ID": "Shuffle", "CLEANUP": "false",
				"IS_KUBERNETES": "true", "RUNNING_MODE": "kubernetes", "KUBERNETES_NAMESPACE": "shuffle",
				"KUBERNETES_SERVICE_HOST": "kubernetes", "KUBERNETES_SERVICE_PORT": "6443",
				"SHUFFLE_MEMCACHED": memcached, "SHUFFLE_WORKER_SERVER_URL": "http://shuffle-workers:33333", "SHUFFLE_SKIP_PIPELINES": "true",
				"SHUFFLE_ORBORUS_EXECUTION_CONCURRENCY": "50",
			})
		})
	}
	group.Wait()
	if t.Failed() {
		t.FailNow()
	}
	if logs := os.Getenv("HA_LOGS"); logs != "" {
		t.Cleanup(func() {
			for name, ctr := range c.containers {
				if out, err := exec.Command("docker", "logs", "-t", ctr.GetContainerID()).CombinedOutput(); err == nil {
					os.WriteFile(filepath.Join(logs, name+".log"), out, 0o644)
				}
			}
		})
	}
	return c
}

// docker runs a docker command for the containers, all at the same time.
func (c *cluster) docker(t *testing.T, command string, names ...string) {
	t.Helper()
	args := strings.Fields(command)
	for _, name := range names {
		args = append(args, c.containers[name].GetContainerID())
	}
	if out, err := exec.Command("docker", args...).CombinedOutput(); err != nil {
		t.Fatalf("docker %s %v: %s: %s", command, names, err, out)
	}
}

// replace restarts a replica the way a rolling update does: it gets SIGTERM,
// and a moment later the service stops sending new connections.
func (c *cluster) replace(t *testing.T, name, port string) {
	t.Helper()
	stopping := func(replica string) {
		if err := call("POST", c.stub+"/stopping?replica="+replica, nil, nil); err != nil {
			t.Error(err)
		}
	}
	time.AfterFunc(time.Second, func() { stopping(name + ":" + port) })
	c.docker(t, "restart -t 30", name)
	stopping("")
}

func call(method, address string, body, answer any) error {
	data := []byte{}
	if body != nil {
		data, _ = json.Marshal(body)
	}
	req, err := http.NewRequest(method, address, bytes.NewReader(data))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+apikey)
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{Timeout: 30 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, err = io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		return fmt.Errorf("%s %s: %d %.300s", method, address, resp.StatusCode, data)
	}
	if answer == nil {
		return nil
	}
	if err := json.Unmarshal(data, answer); err != nil {
		return fmt.Errorf("%s %s: %w: %.300s", method, address, err, data)
	}
	return nil
}

func eventually(t *testing.T, timeout time.Duration, what string, check func() error) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		err := check()
		if err == nil {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s: %s", what, err)
		}
		time.Sleep(time.Second)
	}
}

type object = map[string]any

func action(id, label string, start bool) object {
	return object{
		"app_name": "Shuffle Tools", "app_version": "1.2.0", "app_id": "3e2bdf9d5069fe3f4746c29d68785a6a", "id": id, "name": "repeat_back_to_me",
		"label": label, "environment": "Shuffle", "is_valid": true, "isStartNode": start,
		"parameters": []object{{"name": "call", "value": "$exec", "variant": "STATIC_VALUE", "required": true}},
	}
}

func uuid() string {
	b := make([]byte, 16)
	rand.Read(b)
	b[6], b[8] = b[6]&0x0f|0x40, b[8]&0x3f|0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}

// workflow creates a workflow of four actions, two of them in parallel, and
// with a child also a subflow at the end whose result it waits for.
func (c *cluster) workflow(t *testing.T, name, child, childStart string) (id, start string, steps int) {
	t.Helper()
	ids := []string{uuid(), uuid(), uuid(), uuid()}
	actions, branches, triggers := []object{}, []object{}, []object{}
	for i, id := range ids {
		actions = append(actions, action(id, fmt.Sprintf("step_%d", i), i == 0))
	}
	branch := func(from, to string) {
		branches = append(branches, object{"id": uuid(), "source_id": from, "destination_id": to})
	}
	branch(ids[0], ids[1])
	branch(ids[0], ids[2])
	branch(ids[1], ids[3])
	branch(ids[2], ids[3])
	steps = len(ids)
	if child != "" {
		trigger := uuid()
		triggers = append(triggers, object{
			"app_name": "Shuffle Workflow", "app_version": "1.0.0", "id": trigger, "name": "Shuffle Workflow", "label": "child",
			"trigger_type": "SUBFLOW", "is_valid": true, "environment": "Shuffle",
			"parameters": []object{
				{"name": "workflow", "value": child, "variant": "STATIC_VALUE"}, {"name": "argument", "value": "$exec", "variant": "STATIC_VALUE"},
				{"name": "startnode", "value": childStart, "variant": "STATIC_VALUE"}, {"name": "check_result", "value": "true", "variant": "STATIC_VALUE"},
			},
		})
		branch(ids[3], trigger)
		steps++
	}
	var created struct {
		ID    string `json:"id"`
		Start string `json:"start"`
	}
	if err := call("POST", c.backend+"/api/v1/workflows", object{
		"name": name, "start": ids[0], "is_valid": true, "execution_environment": "onprem",
		"actions": actions, "branches": branches, "triggers": triggers,
	}, &created); err != nil {
		t.Fatal(err)
	}
	return created.ID, created.Start, steps
}

type execution struct {
	ID            string `json:"execution_id"`
	Authorization string `json:"authorization"`
	Success       bool   `json:"success"`
	steps         int
}

type state struct {
	Status  string `json:"status"`
	Results []struct {
		Status string `json:"status"`
		Result string `json:"result"`
		Action struct {
			ID string `json:"id"`
		} `json:"action"`
	} `json:"results"`
}

type expectation struct {
	limit       time.Duration // for the last execution after the load
	appsMayLose bool          // set where a worker dies without notice
	mayReject   bool          // set where a backend, memcached or OpenSearch fails
}

// underLoad starts executions all the time, breaks something, and then expects
// every execution a backend accepted to finish with all results, and no action
// to have run twice.
func (c *cluster) underLoad(t *testing.T, expect expectation, fault func()) {
	t.Helper()
	child, childStart, childSteps := c.workflow(t, "child of "+t.Name(), "", "")
	parent, _, parentSteps := c.workflow(t, "parent of "+t.Name(), child, childStart)

	ctx, cancel := context.WithCancel(context.Background())
	var mu sync.Mutex
	var load sync.WaitGroup
	executions, rejected := []execution{}, 0
	for i := range 4 {
		id, steps := child, childSteps
		if i == 0 {
			id, steps = parent, parentSteps
		}
		load.Go(func() {
			for ctx.Err() == nil {
				started := execution{steps: steps}
				err := call("POST", c.backend+"/api/v1/workflows/"+id+"/execute", object{"execution_argument": "hello", "execution_source": "ha"}, &started)
				mu.Lock()
				if err == nil && started.Success {
					executions = append(executions, started)
				} else {
					rejected++
					t.Logf("not started: %v %+v", err, started)
				}
				mu.Unlock()
				time.Sleep(500 * time.Millisecond)
			}
		})
	}
	time.Sleep(5 * time.Second)
	fault()
	time.Sleep(5 * time.Second)
	cancel()
	load.Wait()

	begin, slowest := time.Now(), time.Duration(0)
	pending, lost := executions, 0
	var apps struct {
		Runs map[string]int `json:"runs"`
		Lost []string       `json:"lost"`
	}
	last := map[string]string{}
	for len(pending) > 0 && time.Since(begin) < expect.limit {
		if err := call("GET", c.stub+"/runs", nil, &apps); err != nil {
			t.Fatal(err)
		}
		next := []execution{}
		for _, e := range pending {
			// The Python SDK gives up the result of an action when its connection
			// is refused. No Shuffle component can tell that the action is done.
			if expect.appsMayLose && slices.Contains(apps.Lost, e.ID) {
				lost++
				continue
			}
			var s state
			err := call("POST", c.backend+"/api/v1/streams/results", object{"execution_id": e.ID, "authorization": e.Authorization}, &s)
			if err == nil && s.Status == "FINISHED" && len(s.Results) == e.steps {
				good := true
				for _, result := range s.Results {
					good = good && result.Status == "SUCCESS"
				}
				if !good {
					t.Errorf("%s finished with a failed step: %+v", e.ID, s)
				}
				slowest = time.Since(begin)
				continue
			}
			last[e.ID] = fmt.Sprintf("%v, %s with %d of %d results", err, s.Status, len(s.Results), e.steps)
			next = append(next, e)
		}
		pending = next
		time.Sleep(time.Second)
	}
	for _, e := range pending {
		t.Errorf("%s did not finish: %s", e.ID, last[e.ID])
	}
	if lost > 0 {
		t.Logf("%d executions left out, the app gave up the result of an action", lost)
	}
	if len(executions) == 0 || rejected > 0 && !expect.mayReject {
		t.Errorf("%d executions started, %d not", len(executions), rejected)
	}
	t.Logf("%d executions, %d not started, the last one finished %s after the load", len(executions), rejected, slowest.Round(time.Second))
}

func (c *cluster) count(index string) (int, error) {
	call("POST", c.opensearch+"/_refresh", nil, nil)
	var answer struct {
		Count int `json:"count"`
	}
	err := call("GET", c.opensearch+"/"+index+"/_count", nil, &answer)
	return answer.Count, err
}

// replica is the address of one backend, which changes with every restart.
func (c *cluster) replica(t *testing.T, name string) string {
	t.Helper()
	endpoint, err := c.containers[name].PortEndpoint(context.Background(), "5001/tcp", "http")
	if err != nil {
		t.Fatal(err)
	}
	return endpoint
}

// schedules run once per interval, whichever backend was asked to start or
// stop them and whichever is still there.
func (c *cluster) schedules(t *testing.T) {
	workflow, startNode, _ := c.workflow(t, t.Name(), "", "")
	id := uuid()
	path := "/api/v1/workflows/" + workflow + "/schedule"
	count := func(workflow string) (n int) {
		t.Helper()
		eventually(t, 20*time.Second, "count executions", func() error {
			var executions []object
			call("POST", c.opensearch+"/_refresh", nil, nil)
			err := call("GET", c.backend+"/api/v1/workflows/"+workflow+"/executions?top=100", nil, &executions)
			n = len(executions)
			return err
		})
		return n
	}

	// A cron schedule runs next to all the rest.
	cron, cronStart, _ := c.workflow(t, t.Name()+" cron", "", "")
	if err := call("POST", c.replica(t, "backend-1")+"/api/v1/workflows/"+cron+"/schedule", object{
		"name": "cron", "frequency": "* * * * *", "execution_argument": "{}", "environment": "onprem", "id": uuid(), "start": cronStart,
	}, nil); err != nil {
		t.Fatal(err)
	}
	cronBegin := time.Now()
	defer func() {
		// The list is cached for a moment, and the last run may just have begun.
		want := int(time.Since(cronBegin).Minutes())
		if n := count(cron); n < want-1 || n > want+1 {
			t.Errorf("cron schedule ran %d times in %d minutes", n, want)
		}
	}()

	begin := func(replica, frequency string) {
		t.Helper()
		if err := call("POST", c.replica(t, replica)+path, object{
			"name": "ha", "frequency": frequency, "execution_argument": "{}", "environment": "onprem", "id": id, "start": startNode,
		}, nil); err != nil {
			t.Fatal(err)
		}
	}
	end := func(replica string) {
		t.Helper()
		if err := call("DELETE", c.replica(t, replica)+path+"/"+id, nil, nil); err != nil {
			t.Fatal(err)
		}
	}
	// runs counts the executions of the next 30 seconds: up to 7 slots of a
	// 5 second interval, and the list may count one run early.
	runs := func() int {
		t.Helper()
		before := count(workflow)
		time.Sleep(30 * time.Second)
		return count(workflow) - before
	}
	expect := func(what string, low, high int) {
		t.Helper()
		if n := runs(); n < low || n > high {
			t.Errorf("%s: %d runs in 30 seconds, want %d to %d", what, n, low, high)
		}
	}

	begin("backend-0", "5")
	time.Sleep(25 * time.Second) // the others have taken it over
	expect("three backends", 5, 8)
	c.docker(t, "kill", "backend-0")
	expect("without the backend that started it", 4, 8)
	c.docker(t, "start", "backend-0")
	time.Sleep(60 * time.Second)

	end("backend-1")
	begin("backend-2", "5")
	expect("stopped and started on different backends", 5, 8)
	end("backend-1")
	begin("backend-2", "10")
	time.Sleep(25 * time.Second)
	expect("changed interval", 2, 4)
	end("backend-1")
	time.Sleep(5 * time.Second)
	expect("stopped", 0, 0)
}

// sessions are known to every backend.
func (c *cluster) sessions(t *testing.T) {
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Timeout: 30 * time.Second, Jar: jar, Transport: &http.Transport{DisableKeepAlives: true}}
	resp, err := client.Post(c.backend+"/api/v1/login", "application/json", strings.NewReader(`{"username":"admin","password":"ha-test-password"}`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("login: %d", resp.StatusCode)
	}
	for range 30 {
		resp, err := client.Get(c.backend + "/api/v1/workflows")
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Errorf("session is not known: %d", resp.StatusCode)
		}
	}
}

// sso checks that an organization requiring single sign-on never accepts a
// password login, on every backend: it answers with the redirect to the
// provider, or with an error when the provider cannot be reached.
func (c *cluster) sso(t *testing.T) {
	var info struct {
		ActiveOrg struct {
			ID string `json:"id"`
		} `json:"active_org"`
	}
	if err := call("GET", c.backend+"/api/v1/getinfo", nil, &info); err != nil {
		t.Fatal(err)
	}
	configure := func(realm string, required bool) {
		t.Helper()
		config := object{"client_id": "shuffle", "SSORequired": required, "role_required": true}
		if realm != "" {
			config["openid_authorization"] = "http://idp/realms/" + realm + "/protocol/openid-connect/auth"
			config["openid_token"] = "http://idp/realms/" + realm + "/protocol/openid-connect/token"
		}
		body := object{"org_id": info.ActiveOrg.ID, "editing": "sso_config", "sso_config": config}
		if err := call("POST", c.backend+"/api/v1/orgs/"+info.ActiveOrg.ID, body, nil); err != nil {
			t.Fatal(err)
		}
	}
	// login answers without a session when single sign-on is required.
	login := func() (int, string, string) {
		resp, err := http.Post(c.backend+"/api/v1/login", "application/json", strings.NewReader(`{"username":"admin","password":"ha-test-password"}`))
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var answer struct {
			Reason string `json:"reason"`
			URL    string `json:"url"`
		}
		json.NewDecoder(resp.Body).Decode(&answer)
		for _, cookie := range resp.Cookies() {
			if cookie.Name == "session_token" && cookie.Value != "" && answer.Reason == "SSO_REDIRECT" {
				t.Errorf("session cookie with the SSO redirect")
			}
		}
		return resp.StatusCode, answer.Reason, answer.URL
	}
	// start follows the redirect like a browser on the login page: no session.
	noRedirect := &http.Client{Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	start := func(path string) (int, string) {
		resp, err := noRedirect.Get(c.backend + path)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode, resp.Header.Get("Location")
	}
	t.Cleanup(func() { configure("", false) })

	configure("ha", true)
	for range 6 {
		status, reason, url := login()
		if status != http.StatusOK || reason != "SSO_REDIRECT" || !strings.HasPrefix(url, "/api/v1/login_openid/start?") {
			t.Errorf("provider reachable: %d %q %q, want the redirect", status, reason, url)
			continue
		}
		if code, location := start(url); code/100 != 3 || !strings.HasPrefix(location, "http://idp/realms/ha/protocol/openid-connect/auth?") {
			t.Errorf("start of the SSO login: %d %q, want the redirect to the provider", code, location)
		}
	}

	configure("missing", true)
	for range 6 {
		status, reason, url := login()
		if status == http.StatusOK && reason != "SSO_REDIRECT" {
			t.Errorf("provider not found: %d %q, password login accepted", status, reason)
		}
		if status == http.StatusOK {
			if code, location := start(url); code/100 == 3 && strings.HasPrefix(location, "http://idp/") {
				t.Errorf("start without provider: %d %q", code, location)
			}
		}
	}

	configure("", false)
	if status, reason, _ := login(); status != http.StatusOK || reason != "" {
		t.Errorf("without single sign-on: %d %q, want a password login", status, reason)
	}
}

// apps replaces every app by deleting it and uploading it again, as tools do
// that keep the version, while others read the app lists all the time.
func (c *cluster) apps(t *testing.T) {
	const count, rounds = 12, 5
	type app struct {
		ID      string `json:"id"`
		Name    string `json:"name"`
		Version string `json:"app_version"`
	}
	upload := func(name string) error {
		return call("PUT", c.backend+"/api/v1/apps", object{
			"name": name, "app_version": "1.0.0", "description": "test", "contact_info": object{"name": "test"}, "environment": "Shuffle", "is_valid": true,
			"actions": []object{{"name": "run", "label": "run", "environment": "Shuffle", "parameters": []object{}}},
		}, nil)
	}
	for i := range count {
		if err := upload(fmt.Sprintf("app %d", i)); err != nil {
			t.Fatalf("first upload: %s", err)
		}
	}

	ctx, cancel := context.WithCancel(context.Background())
	var load sync.WaitGroup
	for range 12 {
		load.Go(func() {
			for ctx.Err() == nil {
				call("GET", c.backend+"/api/v1/apps", nil, nil)
			}
		})
	}
	failed := 0
	for round := range rounds {
		for i := range count {
			name := fmt.Sprintf("app %d", i)
			var list []app
			if err := call("GET", c.backend+"/api/v1/apps", nil, &list); err != nil {
				t.Fatal(err)
			}
			id := ""
			for _, a := range list {
				if a.Name == name {
					id = a.ID
				}
			}
			// The steps have to work at once: nobody waits for a cache.
			if err := call("DELETE", c.backend+"/api/v1/apps/"+id, nil, nil); err != nil {
				failed++
				t.Logf("round %d, delete %s (%s): %s", round, name, id, err)
			}
			if err := upload(name); err != nil {
				failed++
				t.Logf("round %d, upload %s: %s", round, name, err)
			}
		}
	}
	cancel()
	load.Wait()
	if failed > 0 {
		t.Errorf("%d of %d steps failed", failed, count*rounds*2)
	}

	// The lists leave this app out, an upload replaces all earlier copies.
	for i := range 3 {
		id := fmt.Sprintf("subflow-%d", i)
		if err := call("PUT", c.opensearch+"/workflowapp/_doc/"+id+"?refresh=true", object{"id": id, "name": "Shuffle Subflow", "app_version": "1.0.0", "created": 100 + i, "is_valid": true}, nil); err != nil {
			t.Fatal(err)
		}
	}
	for range 2 {
		if err := upload("Shuffle Subflow"); err != nil {
			t.Errorf("upload Shuffle Subflow: %s", err)
		}
	}
	var copies struct {
		Hits struct {
			Hits []struct {
				ID string `json:"_id"`
			} `json:"hits"`
		} `json:"hits"`
	}
	if err := call("POST", c.opensearch+"/workflowapp/_search", object{"query": object{"match_phrase": object{"name": "Shuffle Subflow"}}}, &copies); err != nil {
		t.Fatal(err)
	}
	if len(copies.Hits.Hits) != 1 || copies.Hits.Hits[0].ID != "subflow-0" {
		t.Errorf("Shuffle Subflow: want only subflow-0, got %v", copies.Hits.Hits)
	}
}

func TestHighAvailability(t *testing.T) {
	c := start(t)

	var environments []object
	eventually(t, 4*time.Minute, "first start", func() error {
		return call("GET", c.backend+"/api/v1/getenvironments", nil, &environments)
	})
	t.Run("first start creates one organization", func(t *testing.T) {
		// Every backend initializes on its own; give the last one its time.
		time.Sleep(15 * time.Second)
		for _, index := range []string{"organizations", "users", "environments"} {
			if count, err := c.count(index); err != nil || count != 1 {
				t.Errorf("%s: %d documents, %v", index, count, err)
			}
		}
	})

	t.Run("sessions", c.sessions)
	t.Run("schedules", c.schedules)
	t.Run("apps", c.apps)
	t.Run("sso", c.sso)
	nothing := func() {}
	t.Run("no fault", func(t *testing.T) { c.underLoad(t, expectation{limit: time.Minute}, nothing) })
	if t.Failed() && os.Getenv("HA_KEEP_GOING") == "" {
		t.FailNow()
	}
	for _, fault := range []struct {
		name   string
		expect expectation
		run    func(t *testing.T)
	}{
		{"memcached crashes", expectation{limit: time.Minute, mayReject: true}, func(t *testing.T) {
			c.docker(t, "kill", "memcached-0")
			time.Sleep(10 * time.Second)
			c.docker(t, "start", "memcached-0")
		}},
		{"memcached freezes", expectation{limit: time.Minute, mayReject: true}, func(t *testing.T) {
			c.docker(t, "pause", "memcached-1")
			time.Sleep(10 * time.Second)
			c.docker(t, "unpause", "memcached-1")
		}},
		{"backends restart one after the other", expectation{limit: time.Minute}, func(t *testing.T) {
			for i := range 3 {
				c.replace(t, fmt.Sprintf("backend-%d", i), "5001")
				time.Sleep(20 * time.Second)
			}
		}},
		{"a backend crashes", expectation{limit: 3 * time.Minute, mayReject: true}, func(t *testing.T) {
			c.docker(t, "kill", "backend-0")
			time.Sleep(10 * time.Second)
			c.docker(t, "start", "backend-0")
			time.Sleep(15 * time.Second)
		}},
		{"workers restart one after the other", expectation{limit: time.Minute}, func(t *testing.T) {
			for i := range 3 {
				c.replace(t, fmt.Sprintf("worker-%d", i), "33333")
				time.Sleep(5 * time.Second)
			}
		}},
		{"a worker crashes", expectation{limit: recovery, appsMayLose: true}, func(t *testing.T) {
			c.docker(t, "kill", "worker-0")
			time.Sleep(10 * time.Second)
			c.docker(t, "start", "worker-0")
		}},
		{"a worker freezes", expectation{limit: recovery, appsMayLose: true}, func(t *testing.T) {
			c.docker(t, "pause", "worker-1")
			time.Sleep(15 * time.Second)
			c.docker(t, "unpause", "worker-1")
		}},
		{"two orborus crash", expectation{limit: 4 * time.Minute}, func(t *testing.T) { c.docker(t, "kill", "orborus-0", "orborus-1") }},
		{"opensearch freezes", expectation{limit: 3 * time.Minute, mayReject: true}, func(t *testing.T) {
			c.docker(t, "pause", "opensearch")
			time.Sleep(10 * time.Second)
			c.docker(t, "unpause", "opensearch")
		}},
	} {
		t.Run(fault.name, func(t *testing.T) {
			c.underLoad(t, fault.expect, func() { fault.run(t) })
		})
	}

	// Including subflows, and whatever ran again after its test.
	var apps struct {
		Runs map[string]int `json:"runs"`
	}
	if err := call("GET", c.stub+"/runs", nil, &apps); err != nil {
		t.Fatal(err)
	}
	for run, count := range apps.Runs {
		if count > 1 {
			t.Errorf("action ran %d times: %s", count, run)
		}
	}
}
