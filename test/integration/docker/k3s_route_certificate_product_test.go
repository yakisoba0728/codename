//go:build integration

package docker_test

import (
	"crypto/x509"
	"encoding/json"
	"net"
	"os"
	"slices"

	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// k3sRouteCertificate is the Secret the Gateway listener names. The disposable profile's cert-manager issues it from
// the operator's Certificate of the same name.
const k3sRouteCertificate = "r3b-tls"

// assertCertManagerRoute ties the certificate the Gateway serves on the product route to its cert-manager issuance: the
// served leaf verifies for the route host, it is the Secret's certificate that cert-manager wrote for the Certificate,
// and an approved, Ready CertificateRequest of that Certificate carries the same certificate. A WebSocket upgrade then
// echoes a frame through the same TLS listener to the serving Pod. It returns the leaf.
func (lab *k3sLab) assertCertManagerRoute(pod string) *x509.Certificate {
	lab.t.Helper()
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM([]byte(os.Getenv("R3B_CA"))) {
		lab.t.Fatal("the disposable Gateway CA is missing")
	}
	address := net.JoinHostPort("127.0.0.1", os.Getenv("R3B_PORT"))
	leaf := assertRouteTLS(lab.t, address, s3GatewayHostname, pod, roots).PeerCertificates[0]

	secret := must(lab.admin.CoreV1().Secrets(lab.gateway).Get(lab.ctx, k3sRouteCertificate, meta.GetOptions{}))
	const issuer = "r3b-ca"
	if secret.Annotations["cert-manager.io/certificate-name"] != k3sRouteCertificate || secret.Annotations["cert-manager.io/issuer-name"] != issuer {
		lab.t.Fatalf("the Gateway Secret was not written by cert-manager for Certificate %s and Issuer %s", k3sRouteCertificate, issuer)
	}
	if !samePEMCertificate(secret.Data["tls.crt"], leaf) {
		lab.t.Fatal("the Gateway serves a certificate other than the one cert-manager stored for the route")
	}
	certificate := lab.certManagerObject("certificates/" + k3sRouteCertificate)
	if !certManagerReady(certificate.Status.Conditions, false) || certificate.Spec.SecretName != k3sRouteCertificate ||
		certificate.Spec.IssuerRef.Name != issuer || !slices.Contains(certificate.Spec.DNSNames, s3GatewayHostname) {
		lab.t.Fatalf("the cert-manager Certificate is not Ready for the route host: %+v", certificate)
	}
	var requests struct {
		Items []certManagerResource `json:"items"`
	}
	check(lab.t, json.Unmarshal(lab.certManagerRaw("certificaterequests"), &requests))
	issued := 0
	for _, request := range requests.Items {
		if request.Metadata.Annotations["cert-manager.io/certificate-name"] == k3sRouteCertificate && request.Spec.IssuerRef.Name == issuer &&
			certManagerReady(request.Status.Conditions, true) && samePEMCertificate(request.Status.Certificate, leaf) {
			issued++
		}
	}
	if issued != 1 {
		lab.t.Fatalf("%d approved and Ready CertificateRequests issued the served certificate", issued)
	}
	return leaf
}

type certManagerResource struct {
	Metadata struct {
		Annotations map[string]string `json:"annotations"`
	} `json:"metadata"`
	Spec struct {
		SecretName string   `json:"secretName"`
		DNSNames   []string `json:"dnsNames"`
		IssuerRef  struct {
			Name string `json:"name"`
		} `json:"issuerRef"`
	} `json:"spec"`
	Status struct {
		Conditions  []meta.Condition `json:"conditions"`
		Certificate []byte           `json:"certificate"`
	} `json:"status"`
}

func (lab *k3sLab) certManagerRaw(resource string) []byte {
	lab.t.Helper()
	return must(lab.admin.Discovery().RESTClient().Get().
		AbsPath("/apis/cert-manager.io/v1/namespaces", lab.gateway, resource).DoRaw(lab.ctx))
}

func (lab *k3sLab) certManagerObject(resource string) certManagerResource {
	lab.t.Helper()
	var object certManagerResource
	check(lab.t, json.Unmarshal(lab.certManagerRaw(resource), &object))
	return object
}

func certManagerReady(conditions []meta.Condition, approved bool) bool {
	ready, approval := false, !approved
	for _, condition := range conditions {
		switch condition.Type {
		case "Ready":
			ready = condition.Status == meta.ConditionTrue
		case "Approved":
			approval = condition.Status == meta.ConditionTrue
		case "Denied", "InvalidRequest":
			if condition.Status == meta.ConditionTrue {
				return false
			}
		}
	}
	return ready && approval
}
