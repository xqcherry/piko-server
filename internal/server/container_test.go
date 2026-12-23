package server

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestContainerConfigValidation(t *testing.T) {
	for _, good := range []string{"10.0.0.5", "172.16.4.9", "172.31.255.254", "192.168.1.50"} {
		if e := ValidateContainerIP(good); e != nil {
			t.Errorf("ValidateContainerIP(%q) = %v", good, e)
		}
	}
	for _, bad := range []string{"0.0.0.0", "127.0.0.1", "8.8.8.8", "169.254.1.2", "224.0.0.1", "192.168.1.300", "192.168.1.1/24", "::1", "fd00::1"} {
		if e := ValidateContainerIP(bad); e == nil {
			t.Errorf("ValidateContainerIP(%q) accepted invalid address", bad)
		}
	}
	for _, good := range []string{"127.0.0.1", "0.0.0.0"} {
		if e := ValidateAdminHost(good); e != nil {
			t.Errorf("ValidateAdminHost(%q) = %v", good, e)
		}
	}
	for _, bad := range []string{"", "localhost", "192.168.1.2", "::1", "127.0.0.1:9527"} {
		if e := ValidateAdminHost(bad); e == nil {
			t.Errorf("ValidateAdminHost(%q) accepted invalid host", bad)
		}
	}
}

func TestContainerAddressAndBind(t *testing.T) {
	a := testApp(t)
	a.ContainerIP = "192.168.50.7"
	c := setupConsole(t, a)
	probe, e := Listen("0.0.0.0", 0)
	if e != nil {
		t.Fatal(e)
	}
	port := probe.Addr().(*net.TCPAddr).Port
	probe.Close()
	settings := fmt.Sprintf(`{"name":"Docker","address":"192.168.50.7","port":%d,"cacheMb":32,"scanMinutes":0}`, port)
	c.call("PUT", "settings", settings, 204)
	state := c.call("GET", "state", "", 200)
	var dashboard struct {
		Network struct {
			Addresses []Address `json:"addresses"`
			URL       string    `json:"url"`
		} `json:"network"`
	}
	if e := json.Unmarshal([]byte(state), &dashboard); e != nil {
		t.Fatal(e)
	}
	if len(dashboard.Network.Addresses) != 1 || dashboard.Network.Addresses[0].IP != "192.168.50.7" || dashboard.Network.Addresses[0].Adapter != "Docker 主机" {
		t.Fatalf("unexpected addresses: %+v", dashboard.Network.Addresses)
	}
	wantURL := fmt.Sprintf("https://192.168.50.7:%d", port)
	if dashboard.Network.URL != wantURL {
		t.Fatalf("network url = %q, want %q", dashboard.Network.URL, wantURL)
	}
	inv := c.invitation()
	if inv.Address != wantURL {
		t.Fatalf("invitation address = %q", inv.Address)
	}
	// The listener is bound to 0.0.0.0 inside the container, reachable on loopback.
	cert, e := x509.ParseCertificate(a.net.certificate.Certificate[0])
	if e != nil {
		t.Fatal(e)
	}
	pool := x509.NewCertPool()
	pool.AddCert(cert)
	tr := &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool, ServerName: "127.0.0.1"}}
	t.Cleanup(tr.CloseIdleConnections)
	client := &http.Client{Transport: tr, Timeout: 5 * time.Second}
	m := mobileClient{t, client, fmt.Sprintf("https://127.0.0.1:%d", port), ""}
	var pair struct{ Token string }
	_, body := m.call("POST", "/api/v1/pair", fmt.Sprintf(`{"code":"%s","deviceName":"Docker 测试"}`, inv.Code), "", 201)
	if e := json.Unmarshal(body, &pair); e != nil || pair.Token == "" {
		t.Fatalf("pair failed: %v %s", e, body)
	}
	if !strings.Contains(string(body), `"apiVersion":1`) {
		t.Fatal(string(body))
	}
}
