// Command healthcheck calls the AWS Emulator health route on 127.0.0.1.
//
// The distroless image has no shell and no curl, so the Docker HEALTHCHECK
// uses this small static program instead of healthcheck.sh. It reads the
// port from EMULATOR_HEALTHCHECK_PORT (default 9297) and exits with 0 when
// the route returns HTTP 200.
//
// The emulator creates a new certificate at each start and writes it to
// $HOME/.aws/emulator/<port>/ca.pem. The program trusts only the
// certificates in that file and verifies the certificate of 127.0.0.1.
// Before the emulator writes ca.pem, the check reports unhealthy.
// With the TLS front end, it also waits until the front end is ready.
//
// Maintainer: Yurii Serhiichuk <yurii@serhiichuk.dev>
// SPDX-License-Identifier: Apache-2.0
package main

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

func main() {
	port := os.Getenv("EMULATOR_HEALTHCHECK_PORT")
	if port == "" {
		port = "9297"
	}
	frontEnd := os.Getenv("EMULATOR_TLS_NAMES")+os.Getenv("EMULATOR_TLS_CA_CERT")+os.Getenv("EMULATOR_HTTP_PORT") != ""
	home, err := os.UserHomeDir()
	if err == nil {
		err = check(filepath.Join(home, ".aws", "emulator", port), "127.0.0.1:"+port, frontEnd)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "unhealthy:", err)
		os.Exit(1)
	}
}

// check calls https://<addr>/__admin/health and trusts only the
// certificates in <runDir>/ca.pem. With frontEnd, it first requires a
// non-empty <runDir>/tls-ca.pem, which the front end writes when it is ready.
func check(runDir, addr string, frontEnd bool) error {
	if frontEnd {
		if st, err := os.Stat(filepath.Join(runDir, "tls-ca.pem")); err != nil || st.Size() == 0 {
			return errors.New("the TLS front end is not ready")
		}
	}
	data, err := os.ReadFile(filepath.Join(runDir, "ca.pem"))
	if err != nil {
		return fmt.Errorf("the emulator certificate is not ready: %w", err)
	}
	// With the TLS front end, ca.pem holds the front end CA and the emulator
	// certificate. 127.0.0.1 reaches the emulator directly, so the emulator
	// certificate in the file verifies the connection.
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(data) {
		return errors.New("the emulator certificate is not ready: ca.pem has no certificate")
	}
	client := &http.Client{
		Timeout: 4 * time.Second,
		Transport: &http.Transport{
			TLSClientConfig:   &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12},
			DisableKeepAlives: true,
		},
	}
	resp, err := client.Get("https://" + addr + "/__admin/health")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return nil
}
