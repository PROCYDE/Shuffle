// Command stub stands in for everything around Shuffle in the HA tests: the
// Kubernetes services of the backends and workers, the Kubernetes API, the
// apps and an OpenID provider. It runs in one container with all their
// network aliases.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math/rand"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"syscall"
	"time"
)

func main() {
	// Listen first: a connection of the probes could otherwise use the port.
	backendsListener, workersListener := listen(":5001"), listen(":33333")
	backends := newService("backends", os.Getenv("BACKENDS"))
	workers := newService("workers", os.Getenv("WORKERS"))
	go backends.serve(backendsListener)
	go workers.serve(workersListener)
	go func() {
		log.Fatal(http.ListenAndServeTLS(":6443", "/certs/tls.crt", "/certs/tls.key", http.HandlerFunc(kubernetes)))
	}()
	a := &apps{runs: map[string]int{}, parents: map[string]string{}, backends: backends.client(0), workers: workers.client(10 * time.Second)}
	http.HandleFunc("POST /api/v1/run", a.run)
	http.HandleFunc("GET /runs", a.list)
	http.HandleFunc("POST /stopping", func(w http.ResponseWriter, r *http.Request) {
		for _, s := range []*service{backends, workers} {
			s.mu.Lock()
			// Like a readiness probe: a replica that comes back has to answer first.
			delete(s.ready, s.stopping)
			s.stopping = r.FormValue("replica")
			s.mu.Unlock()
		}
		fmt.Fprint(w, "{}")
	})
	http.HandleFunc("GET /realms/ha/.well-known/openid-configuration", discovery)
	log.Fatal(http.ListenAndServe(":80", nil))
}

// discovery is the discovery document of an OpenID provider. Logins only
// start there: no test completes one.
func discovery(w http.ResponseWriter, r *http.Request) {
	issuer := "http://" + r.Host + "/realms/ha"
	json.NewEncoder(w).Encode(map[string]any{
		"issuer":                                issuer,
		"authorization_endpoint":                issuer + "/protocol/openid-connect/auth",
		"token_endpoint":                        issuer + "/protocol/openid-connect/token",
		"jwks_uri":                              issuer + "/protocol/openid-connect/certs",
		"response_types_supported":              []string{"code"},
		"subject_types_supported":               []string{"public"},
		"id_token_signing_alg_values_supported": []string{"RS256"},
	})
}

// service balances connections like a Kubernetes service without a readiness
// probe: a stopped replica leaves after a moment, a frozen one stays.
type service struct {
	name     string
	mu       sync.Mutex
	replicas []string
	ready    map[string]string // replica to IP address
	stopping string            // replica that no longer gets new connections
}

func newService(name, replicas string) *service {
	s := &service{name: name, replicas: strings.Split(replicas, ","), ready: map[string]string{}}
	for _, replica := range s.replicas {
		go func() {
			host, port, _ := net.SplitHostPort(replica)
			address := ""
			for ; ; time.Sleep(time.Second) {
				// Looked up only when needed: Docker's DNS loses some of many requests.
				if address == "" {
					if ips, err := net.LookupHost(host); err == nil {
						address = net.JoinHostPort(ips[0], port)
					}
				}
				conn, err := net.DialTimeout("tcp", address, 2*time.Second)
				if err == nil {
					conn.Close()
				}
				s.mu.Lock()
				if err == nil {
					s.ready[replica] = address
				} else {
					delete(s.ready, replica)
					address = ""
				}
				s.mu.Unlock()
			}
		}()
	}
	return s
}

func (s *service) dial() (net.Conn, error) {
	s.mu.Lock()
	ready := []string{}
	for _, replica := range s.replicas {
		if address := s.ready[replica]; address != "" && replica != s.stopping {
			ready = append(ready, address)
		}
	}
	s.mu.Unlock()
	if len(ready) == 0 {
		return nil, &net.OpError{Op: "dial", Net: "tcp", Err: syscall.ECONNREFUSED}
	}
	return net.DialTimeout("tcp", ready[rand.Intn(len(ready))], 5*time.Second)
}

func listen(address string) net.Listener {
	listener, err := net.Listen("tcp", address)
	if err != nil {
		log.Fatal(err)
	}
	return listener
}

func (s *service) serve(listener net.Listener) {
	for {
		client, err := listener.Accept()
		if err != nil {
			log.Fatal(err)
		}
		go func() {
			replica, err := s.dial()
			if err != nil {
				log.Printf("%s: %s", s.name, err)
				client.(*net.TCPConn).SetLinger(0)
				client.Close()
				return
			}
			go func() {
				io.Copy(replica, client)
				replica.Close()
			}()
			io.Copy(client, replica)
			client.Close()
		}()
	}
}

// client connects to a replica directly, so that a refused connection is seen
// as such. Every request gets a connection of its own, as in the Python SDK.
func (s *service) client(timeout time.Duration) *http.Client {
	return &http.Client{Timeout: timeout, Transport: &http.Transport{
		DisableKeepAlives: true,
		DialContext:       func(context.Context, string, string) (net.Conn, error) { return s.dial() },
	}}
}

// kubernetes answers that every app is already deployed, and accepts whatever
// orborus creates.
func kubernetes(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if r.Method != http.MethodGet {
		w.WriteHeader(http.StatusCreated)
		io.Copy(w, r.Body)
		return
	}
	if !strings.HasSuffix(r.URL.Path, "/deployments") {
		w.WriteHeader(http.StatusNotFound)
		fmt.Fprint(w, `{"kind":"Status","apiVersion":"v1","status":"Failure","reason":"NotFound","code":404}`)
		return
	}
	items := []string{}
	for _, name := range []string{"shuffle-workers", "shuffle-tools-1-2-0", "shuffle-subflow-1-0-0", "shuffle-subflow-1-1-0"} {
		items = append(items, fmt.Sprintf(`{"metadata":{"name":%q},"status":{"availableReplicas":1}}`, name))
	}
	fmt.Fprintf(w, `{"kind":"DeploymentList","apiVersion":"apps/v1","items":[%s]}`, strings.Join(items, ","))
}

// apps runs the actions. It counts the runs of every action and sends the
// results the way the Python SDK does.
type apps struct {
	mu                sync.Mutex
	runs              map[string]int
	parents           map[string]string // subflow to the execution that waits for it
	lost              []string          // executions that miss a result that was given up
	backends, workers *http.Client
}

type request struct {
	ExecutionID   string          `json:"execution_id"`
	Authorization string          `json:"authorization"`
	BaseURL       string          `json:"base_url"`
	Action        json.RawMessage `json:"action"`
	Execution     struct {
		Argument string `json:"execution_argument"`
	} `json:"workflow_execution"`
}

func (a *apps) list(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	defer a.mu.Unlock()
	json.NewEncoder(w).Encode(map[string]any{"runs": a.runs, "lost": a.lost})
}

func (a *apps) run(w http.ResponseWriter, r *http.Request) {
	var req request
	var action struct {
		ID         string `json:"id"`
		AppName    string `json:"app_name"`
		Parameters []struct {
			Name  string `json:"name"`
			Value string `json:"value"`
		} `json:"parameters"`
	}
	err := json.NewDecoder(r.Body).Decode(&req)
	if err == nil {
		err = json.Unmarshal(req.Action, &action)
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	a.mu.Lock()
	a.runs[req.ExecutionID+" "+action.ID]++
	a.mu.Unlock()
	fmt.Fprint(w, `{"success":true}`)

	go func() {
		started := time.Now().Unix()
		time.Sleep(time.Duration(100+rand.Intn(400)) * time.Millisecond)
		params := map[string]string{}
		for _, param := range action.Parameters {
			params[param.Name] = strings.ReplaceAll(param.Value, "$exec", req.Execution.Argument)
		}
		result := params["call"]
		if strings.HasPrefix(action.AppName, "shuffle-subflow") {
			result = a.subflow(req, params)
		}
		a.send(req, result, started)
	}()
}

func (a *apps) subflow(req request, params map[string]string) string {
	query := url.Values{
		"source_workflow": {params["source_workflow"]}, "source_node": {params["source_node"]}, "start": {params["startnode"]},
		"source_execution": {req.ExecutionID}, "source_auth": {req.Authorization},
	}
	target := "http://shuffle-backend:5001/api/v1/workflows/" + params["workflow"] + "/execute?" + query.Encode()
	// The app tries up to three times, but only when there is no answer.
	for attempt := 0; attempt < 3; attempt++ {
		post, err := http.NewRequest(http.MethodPost, target, strings.NewReader(params["argument"]))
		if err != nil {
			return err.Error()
		}
		post.Header.Set("Authorization", "Bearer "+params["user_apikey"])
		post.Header.Set("Content-Type", "application/json")
		resp, err := a.backends.Do(post)
		if err != nil {
			log.Printf("[%s] subflow: %s", req.ExecutionID, err)
			continue
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		var child struct {
			ID string `json:"execution_id"`
		}
		if json.Unmarshal(body, &child) == nil && child.ID != "" {
			a.mu.Lock()
			a.parents[child.ID] = req.ExecutionID
			a.mu.Unlock()
		}
		return string(body)
	}
	return "the subflow could not be started"
}

func (a *apps) send(req request, result string, started int64) {
	body, _ := json.Marshal(map[string]any{
		"action": req.Action, "execution_id": req.ExecutionID, "authorization": req.Authorization,
		"result": result, "started_at": started, "completed_at": time.Now().Unix(), "status": "SUCCESS",
	})
	// With APPS_REPEAT, as an SDK that repeats a result after every failure.
	attempts, repeat := 10, os.Getenv("APPS_REPEAT") != ""
	if repeat {
		attempts = 60
	}
	for attempt := 0; attempt < attempts; attempt++ {
		resp, err := a.workers.Post(req.BaseURL+"/api/v1/streams", "application/json", bytes.NewReader(body))
		if err == nil {
			answer, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK || resp.StatusCode == http.StatusCreated {
				return
			}
			log.Printf("[%s] result: %d %s", req.ExecutionID, resp.StatusCode, answer)
		} else {
			log.Printf("[%s] result: %s", req.ExecutionID, err)
			// The SDK gives up after a refused connection and after a timeout.
			var network net.Error
			if !repeat && (errors.Is(err, syscall.ECONNREFUSED) || errors.As(err, &network) && network.Timeout()) {
				log.Printf("[%s] result given up", req.ExecutionID)
				a.mu.Lock()
				for id := req.ExecutionID; id != ""; id = a.parents[id] {
					a.lost = append(a.lost, id)
				}
				a.mu.Unlock()
				return
			}
		}
		time.Sleep(time.Duration(rand.Intn(11)) * 100 * time.Millisecond)
	}
	log.Printf("[%s] result not accepted", req.ExecutionID)
}
