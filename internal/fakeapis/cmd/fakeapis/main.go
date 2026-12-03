// Command fakeapis runs the fake cloud and Cloudflare APIs of package fakeapis for CI
// (.github/scripts/fake-apis.sh).
//
//	fakeapis -write-certs <dir>
//	fakeapis -cert cert.pem -key key.pem [-listen :443] [-admin :8080] [-pool <ip>=<dir>,...] [-boot 5s]
//
// -write-certs makes a CA and a certificate for the fake host names and exits. Otherwise it serves
// the fakes over TLS on -listen and the state (GET /state, plain HTTP) on -admin, and logs every
// request without its headers (no token reaches the log).
package main

import (
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/coollabsio/terraform-provider-coolify/internal/fakeapis"
)

func main() {
	writeCerts := flag.String("write-certs", "", "write ca.pem, cert.pem and key.pem into this directory and exit")
	cert := flag.String("cert", "", "TLS certificate (PEM)")
	key := flag.String("key", "", "TLS key (PEM)")
	listen := flag.String("listen", ":443", "address of the fake APIs (TLS)")
	admin := flag.String("admin", ":8080", "address of the state endpoint (plain HTTP)")
	pool := flag.String("pool", "", "pool servers: <ip>=<directory that is their /root/.ssh>, comma separated")
	boot := flag.Duration("boot", 5*time.Second, "how long a new machine starts before it runs")
	cloudToken := flag.String("cloud-token", fakeapis.DefaultCloudToken, "the token of every cloud")
	cloudflareToken := flag.String("cloudflare-token", fakeapis.DefaultCloudflareToken, "the Cloudflare token")
	zone := flag.String("zone", fakeapis.DefaultZone, "the Cloudflare zone")
	flag.Parse()

	if *writeCerts != "" {
		if err := fakeapis.WriteCertificates(*writeCerts); err != nil {
			log.Fatal(err)
		}
		return
	}
	servers, err := parsePool(*pool)
	if err != nil {
		log.Fatal(err)
	}
	s := fakeapis.New(fakeapis.Config{
		CloudToken: *cloudToken, CloudflareToken: *cloudflareToken, Zone: *zone, Pool: servers, Boot: *boot,
	})
	errs := make(chan error, 2)
	go func() {
		srv := &http.Server{Addr: *admin, Handler: s.AdminHandler(), ReadHeaderTimeout: 10 * time.Second}
		errs <- srv.ListenAndServe()
	}()
	go func() {
		srv := &http.Server{Addr: *listen, Handler: logRequests(s.Handler()), ReadHeaderTimeout: 10 * time.Second}
		errs <- srv.ListenAndServeTLS(*cert, *key)
	}()
	log.Printf("fake APIs on %s (%s), state on %s, %d pool servers", *listen, strings.Join(fakeapis.Hosts, ", "), *admin, len(servers))
	log.Fatal(<-errs)
}

// parsePool reads "<ip>=<dir>,<ip>=<dir>".
func parsePool(value string) ([]fakeapis.PoolServer, error) {
	var servers []fakeapis.PoolServer
	for item := range strings.SplitSeq(value, ",") {
		if item = strings.TrimSpace(item); item == "" {
			continue
		}
		ip, dir, ok := strings.Cut(item, "=")
		if !ok || ip == "" || dir == "" {
			return nil, fmt.Errorf("pool server %q: want <ip>=<dir>", item)
		}
		if st, err := os.Stat(dir); err != nil || !st.IsDir() {
			return nil, errors.Join(fmt.Errorf("pool server %s: %s is no directory", ip, dir), err)
		}
		servers = append(servers, fakeapis.PoolServer{IP: ip, Dir: dir})
	}
	return servers, nil
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(status int) {
	w.status = status
	w.ResponseWriter.WriteHeader(status)
}

// logRequests logs method, host, path (with the query) and the answer's status of every request.
func logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(sw, r)
		log.Printf("%s %s%s -> %d", r.Method, r.Host, r.URL.RequestURI(), sw.status)
	})
}
