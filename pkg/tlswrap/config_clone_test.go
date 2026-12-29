package tlswrap

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"testing"
)

func TestWithTLSConfigClone(t *testing.T) {
	cfg := &tls.Config{ServerName: "original.example"}
	tw, err := New(WithTLSConfig(cfg))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tw.Close(context.Background()) })
	cfg.ServerName = "changed.example"
	if got := tw.cfg.ServerName; got != "original.example" {
		t.Fatalf("got server name %q, want original.example", got)
	}
}

func TestLeafOnlyPreservesBaseCAPools(t *testing.T) {
	for _, withPools := range []bool{false, true} {
		t.Run(map[bool]string{false: "default", true: "custom"}[withPools], func(t *testing.T) {
			cfg := &tls.Config{}
			if withPools {
				cfg.RootCAs = x509.NewCertPool()
				cfg.ClientCAs = x509.NewCertPool()
			}
			tw, err := New(WithTLSConfig(cfg), WithLeafCert("testdata/set1/profile.key", "testdata/set1/profile.crt"))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = tw.Close(context.Background()) })
			if got := tw.cfgc.Load().RootCAs; got != cfg.RootCAs {
				t.Error("client config did not preserve base RootCAs")
			}
			if got := tw.cfgs.Load().ClientCAs; got != cfg.ClientCAs {
				t.Error("server config did not preserve base ClientCAs")
			}
		})
	}
}

func TestWithTLSConfigNil(t *testing.T) {
	if _, err := New(WithTLSConfig(nil)); err == nil {
		t.Fatal("expected error for nil TLS config")
	}
}
