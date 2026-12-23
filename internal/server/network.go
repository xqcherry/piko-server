package server

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"net"
	"slices"
	"sort"
	"strconv"
	"sync"
	"time"
)

type network struct {
	sync.Mutex
	url         string
	certificate tls.Certificate
	fingerprint string
	listener    net.Listener
	stop        context.CancelFunc
	notice      string
}
type Address struct {
	IP      string `json:"ip"`
	Adapter string `json:"adapter"`
}

// ValidateAdminHost allows only loopback (host deployment) or the wildcard address
// used inside a container whose published port is bound to the host loopback.
func ValidateAdminHost(host string) error {
	ip := net.ParseIP(host)
	if ip == nil || ip.To4() == nil || (!ip.IsLoopback() && !ip.IsUnspecified()) {
		return fmt.Errorf("管理地址仅允许本机回环或容器内 0.0.0.0：%q", host)
	}
	return nil
}

// ValidateContainerIP requires an explicit private IPv4 address so a container
// never advertises a public or loopback address in pairing invitations.
func ValidateContainerIP(raw string) error {
	if raw == "" {
		return nil
	}
	ip := net.ParseIP(raw)
	if ip == nil || ip.To4() == nil || !ip.IsPrivate() {
		return fmt.Errorf("container-ip 必须是显式私网 IPv4 地址：%q", raw)
	}
	return nil
}

func (a *App) addresses() []Address {
	if a.ContainerIP != "" {
		return []Address{{IP: a.ContainerIP, Adapter: "Docker 主机"}}
	}
	out := []Address{}
	interfaces, _ := net.Interfaces()
	for _, iface := range interfaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addresses, _ := iface.Addrs()
		for _, addr := range addresses {
			if n, ok := addr.(*net.IPNet); ok && n.IP.To4() != nil && n.IP.IsPrivate() {
				out = append(out, Address{IP: n.IP.String(), Adapter: iface.Name})
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Adapter < out[j].Adapter })
	return append(out, Address{IP: "127.0.0.1", Adapter: "仅本机测试"})
}
func (a *App) networkInfo() map[string]any {
	a.net.Lock()
	defer a.net.Unlock()
	return map[string]any{"url": a.net.url, "notice": a.net.notice, "addresses": a.addresses(), "fingerprint": a.net.fingerprint}
}

// The self-signed certificate is the server identity. Clients pin its complete SHA-256
// fingerprint from the admin screen rather than trusting arbitrary LAN certificates.
func (a *App) loadIdentity() error {
	var cert, secret []byte
	err := a.db.QueryRow("SELECT certificate,private_key FROM identity WHERE slot=1").Scan(&cert, &secret)
	if errors.Is(err, sql.ErrNoRows) {
		key, e := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if e != nil {
			return e
		}
		now := time.Now()
		tpl := &x509.Certificate{
			Subject:   pkix.Name{CommonName: "Piko Server"},
			NotBefore: now.Add(-24 * time.Hour), NotAfter: now.AddDate(10, 0, 0),
			KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
			DNSNames: []string{"piko.local"}, IPAddresses: []net.IP{net.IPv4(127, 0, 0, 1)},
		}
		cert, e = x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
		if e != nil {
			return e
		}
		secret, e = x509.MarshalPKCS8PrivateKey(key)
		if e != nil {
			return e
		}
		if _, e = a.db.Exec("INSERT INTO identity VALUES(1,?,?)", cert, secret); e != nil {
			return e
		}
	} else if err != nil {
		return err
	}
	key, err := x509.ParsePKCS8PrivateKey(secret)
	if err != nil {
		return err
	}
	sum := sha256.Sum256(cert)
	a.net.certificate = tls.Certificate{Certificate: [][]byte{cert}, PrivateKey: key}
	a.net.fingerprint = hex.EncodeToString(sum[:])
	return nil
}
func (a *App) startNetwork() {
	s, e := a.settings(a.ctx)
	if e == nil {
		e = a.configure(a.ctx, s, false)
	}
	if e != nil {
		a.net.Lock()
		a.net.notice = "手机接口未开启，请检查本机 IP 或端口后重新保存设置。"
		a.net.Unlock()
		log.Print("手机接口启动失败，请在本机管理页检查网络设置")
	}
}
func (a *App) stopNetwork() {
	if a.net.stop != nil {
		a.net.stop()

		a.net.stop = nil
		a.net.listener = nil
	}
	a.net.url = ""
	a.pairing.clear()
}
func (a *App) configure(ctx context.Context, s Settings, save bool) error {
	a.net.Lock()
	defer a.net.Unlock()
	if a.ctx.Err() != nil {
		return a.ctx.Err()
	}
	target := ""
	if s.Address != "" {
		if !slices.ContainsFunc(a.addresses(), func(addr Address) bool { return addr.IP == s.Address }) {
			return &settingError{"请选择可用的本机局域网地址"}
		}
		target = "https://" + net.JoinHostPort(s.Address, strconv.Itoa(s.Port))
	}
	var next net.Listener
	if target != "" && target != a.net.url {
		bind := s.Address
		if a.ContainerIP != "" {
			bind = "0.0.0.0"
		}
		l, e := Listen(bind, s.Port)
		if e != nil {
			return &settingError{fmt.Sprintf("端口 %d 不可用，请更换端口", s.Port)}
		}
		next = tls.NewListener(l, &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{a.net.certificate}})
	}
	if save {
		_, e := a.db.ExecContext(ctx, "UPDATE settings SET name=?,address=?,port=?,scan_minutes=?,cache_mb=? WHERE slot=1", s.Name, s.Address, s.Port, s.ScanMinutes, s.CacheMB)
		if e != nil {
			if next != nil {
				next.Close()
			}
			return e
		}
	}
	a.net.notice = ""
	if target == a.net.url {
		return nil
	}
	a.stopNetwork()
	if next != nil {
		run, stop := context.WithCancel(a.ctx)
		a.net.stop = stop
		a.net.listener = next
		a.net.url = target
		a.wg.Add(1)
		go func() {
			defer a.wg.Done()
			e := Serve(run, next, a.Mobile())
			if run.Err() == nil && e != nil {
				a.net.Lock()
				if a.net.listener == next {
					a.stopNetwork()
					a.net.notice = "手机连接已中断，请检查网络后重新保存设置。"
				}
				a.net.Unlock()
			}
		}()
	}
	return nil
}
