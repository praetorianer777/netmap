package main

import (
	"bytes"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/praetorianer777/netmap/internal/req"
)

func TestScrubKubectlRemovesRealNames(t *testing.T) {
	req.Verifies(t, "NETMAP-R136")
	dst := filepath.Join(t.TempDir(), "out")
	var rep bytes.Buffer
	if err := run("testdata/kubectl", dst, &rep); err != nil {
		t.Fatal(err)
	}
	got := readTree(t, dst)
	if len(got) != 1 {
		t.Fatalf("want one output file, got %d", len(got))
	}
	var name, text string
	for name, text = range got {
	}
	for _, real := range []string{"gitea", "fakeburrow", "homelab", "192.168.50."} {
		if strings.Contains(strings.ToLower(name+"\n"+text), real) {
			t.Errorf("real value %q left in the output", real)
		}
	}

	items := dig(decode(t, text), "items").([]any)
	byKind := map[string][]any{}
	for _, it := range items {
		k := dig(it, "kind").(string)
		byKind[k] = append(byKind[k], it)
	}
	node, deploy, rs, svc, slice, ing := byKind["Node"][0], byKind["Deployment"][0], byKind["ReplicaSet"][0],
		byKind["Service"][0], byKind["EndpointSlice"][0], byKind["Ingress"][0]
	app, dns := byKind["Pod"][0], byKind["Pod"][1]
	str := func(v any, path ...any) string {
		s, _ := dig(v, path...).(string)
		return s
	}

	nodeName := str(node, "metadata", "name")
	for _, v := range []string{
		str(node, "metadata", "labels", "kubernetes.io/hostname"), str(node, "status", "addresses", 1, "address"),
		str(app, "spec", "nodeName"), str(dns, "spec", "nodeName"), str(slice, "endpoints", 0, "nodeName"),
	} {
		if v != nodeName {
			t.Error("node name is not the same in node, label, address, pods and endpoints")
		}
	}
	if str(node, "status", "addresses", 0, "address") != str(app, "status", "hostIP") ||
		str(ing, "status", "loadBalancer", "ingress", 0, "ip") != str(app, "status", "hostIP") {
		t.Error("node address differs between node, pod and ingress status")
	}

	subset := func(sel, labels any) bool {
		sm, _ := sel.(map[string]any)
		lm, _ := labels.(map[string]any)
		for k, v := range sm {
			if lm[k] != v {
				return false
			}
		}
		return len(sm) > 0
	}
	if !subset(dig(deploy, "spec", "selector", "matchLabels"), dig(deploy, "spec", "template", "metadata", "labels")) ||
		!subset(dig(deploy, "spec", "selector", "matchLabels"), dig(app, "metadata", "labels")) ||
		!subset(dig(rs, "spec", "selector", "matchLabels"), dig(app, "metadata", "labels")) ||
		!subset(dig(svc, "spec", "selector"), dig(app, "metadata", "labels")) {
		t.Error("a selector no longer matches the labels it selected")
	}
	if dig(deploy, "spec", "template", "metadata", "labels") == nil ||
		len(dig(app, "metadata", "labels").(map[string]any)) != 4 {
		t.Error("labels lost")
	}
	if str(rs, "metadata", "ownerReferences", 0, "name") != str(deploy, "metadata", "name") ||
		str(app, "metadata", "ownerReferences", 0, "name") != str(rs, "metadata", "name") ||
		str(slice, "endpoints", 0, "targetRef", "name") != str(app, "metadata", "name") {
		t.Error("an owner or target reference no longer names its object")
	}
	if !strings.HasPrefix(str(rs, "metadata", "name"), str(deploy, "metadata", "name")+"-") {
		t.Error("the replica set name no longer starts with its deployment's name")
	}
	if str(ing, "spec", "rules", 0, "http", "paths", 0, "backend", "service", "name") != str(svc, "metadata", "name") ||
		str(slice, "metadata", "labels", "kubernetes.io/service-name") != str(svc, "metadata", "name") {
		t.Error("ingress backend or endpoint slice no longer names its service")
	}
	if str(slice, "endpoints", 0, "addresses", 0) != str(app, "status", "podIP") {
		t.Error("endpoint address differs from the pod address")
	}

	host := str(ing, "spec", "rules", 0, "host")
	_, domain, _ := strings.Cut(host, ".")
	if str(ing, "spec", "tls", 0, "hosts", 0) != host || str(ing, "spec", "tls", 0, "hosts", 1) != "*."+domain {
		t.Error("TLS hosts no longer match the ingress host and its domain")
	}
	for _, c := range []any{app, dns} {
		for _, ctr := range dig(c, "spec", "containers").([]any) {
			if img := str(ctr, "image"); strings.Contains(img, "/") {
				t.Errorf("image %q keeps its registry", img)
			}
		}
	}
	if str(dns, "metadata", "namespace") != "kube-system" || str(dns, "metadata", "labels", "k8s-app") == "" {
		t.Error("system namespace or label changed")
	}
	if str(app, "metadata", "namespace") != str(svc, "metadata", "namespace") ||
		str(app, "metadata", "namespace") != str(slice, "endpoints", 0, "targetRef", "namespace") {
		t.Error("application namespace not replaced consistently")
	}
	if str(app, "spec", "serviceAccountName") == "" || str(app, "spec", "volumes", 0, "configMap", "name") == "" ||
		str(app, "spec", "containers", 0, "volumeMounts", 0, "mountPath") == "" {
		t.Error("a field was dropped instead of scrubbed")
	}
}

func TestScrubKubectlHidesSoftware(t *testing.T) {
	req.Verifies(t, "NETMAP-R141")
	dst := filepath.Join(t.TempDir(), "out")
	var rep bytes.Buffer
	if err := run("testdata/kubectl-software", dst, &rep); err != nil {
		t.Fatal(err)
	}
	got := readTree(t, dst)
	var name, text string
	for name, text = range got {
	}
	for _, real := range []string{"nextcloud", "postgres", "cloudnative", "fakevendor", "cloudfarm", "coredns", "library",
		"28.0.1", "16.1", "4.5.2", "1.11.1", "1111111111", "/var/www", "html", "config.php", "db-pass", "db-creds",
		"/run/", "-sa\"", "migrate", "occ", "upgrade", "set -e", "docker.io", "ghcr.io", "registry.k8s.io",
		"ubuntu", "22.04", "5.15.0", "containerd", "k3s", "cattle", "rancher", "helm", "1.28.5", "1.7.11", "3.9.2", "2222222222"} {
		if strings.Contains(strings.ToLower(name+"\n"+text), real) {
			t.Errorf("real value %q left in the output", real)
		}
	}

	items := dig(decode(t, text), "items").([]any)
	byKind := map[string][]any{}
	for _, it := range items {
		k := dig(it, "kind").(string)
		byKind[k] = append(byKind[k], it)
	}
	deploy, rs, svc, slice, ing := byKind["Deployment"][0], byKind["ReplicaSet"][0], byKind["Service"][0],
		byKind["EndpointSlice"][0], byKind["Ingress"][0]
	app, db, dns := byKind["Pod"][0], byKind["Pod"][1], byKind["Pod"][2]
	str := func(v any, path ...any) string {
		s, _ := dig(v, path...).(string)
		return s
	}
	subset := func(sel, labels any) bool {
		sm, _ := sel.(map[string]any)
		lm, _ := labels.(map[string]any)
		for k, v := range sm {
			if lm[k] != v {
				return false
			}
		}
		return len(sm) > 0
	}

	if !subset(dig(deploy, "spec", "selector", "matchLabels"), dig(app, "metadata", "labels")) ||
		!subset(dig(deploy, "spec", "selector", "matchLabels"), dig(deploy, "spec", "template", "metadata", "labels")) ||
		!subset(dig(svc, "spec", "selector"), dig(app, "metadata", "labels")) {
		t.Error("a selector no longer matches the labels it selected")
	}
	for k := range dig(app, "metadata", "labels").(map[string]any) {
		if strings.Contains(k, "/") && !strings.HasPrefix(k, "app.kubernetes.io/") && !strings.HasPrefix(k, "example.test/label-") {
			t.Errorf("vendor label key %q kept", k)
		}
	}
	if _, ok := dig(deploy, "metadata", "labels").(map[string]any)["app.kubernetes.io/name"]; !ok {
		t.Error("well-known label key replaced")
	}
	if str(rs, "metadata", "ownerReferences", 0, "name") != str(deploy, "metadata", "name") ||
		str(app, "metadata", "ownerReferences", 0, "name") != str(rs, "metadata", "name") ||
		!strings.HasPrefix(str(app, "metadata", "name"), str(app, "metadata", "generateName")) ||
		str(slice, "endpoints", 0, "targetRef", "name") != str(app, "metadata", "name") ||
		str(db, "metadata", "labels", "statefulset.kubernetes.io/pod-name") != str(db, "metadata", "name") ||
		str(db, "spec", "hostname") != str(db, "metadata", "name") {
		t.Error("an owner or target reference no longer names its object")
	}
	if !strings.HasPrefix(str(rs, "metadata", "name"), str(deploy, "metadata", "name")+"-") ||
		!strings.HasPrefix(str(db, "metadata", "labels", "controller-revision-hash"), str(db, "metadata", "ownerReferences", 0, "name")+"-") {
		t.Error("generated names no longer start with their owner's name")
	}
	if str(ing, "spec", "rules", 0, "http", "paths", 0, "backend", "service", "name") != str(svc, "metadata", "name") ||
		str(slice, "metadata", "labels", "kubernetes.io/service-name") != str(svc, "metadata", "name") ||
		str(svc, "spec", "ports", 0, "targetPort") != str(app, "spec", "containers", 0, "ports", 0, "name") {
		t.Error("ingress, endpoint slice or service no longer names its target")
	}
	if dig(deploy, "spec", "replicas") != 2.0 || dig(svc, "spec", "ports", 0, "port") != 8080.0 ||
		str(svc, "spec", "ports", 0, "protocol") != "TCP" {
		t.Error("numbers or protocols changed")
	}
	if str(dns, "metadata", "namespace") != "kube-system" || str(app, "metadata", "namespace") == "cloudfarm" ||
		str(app, "metadata", "namespace") != str(svc, "metadata", "namespace") {
		t.Error("namespaces not handled: system kept, others replaced consistently")
	}

	imageRe := regexp.MustCompile(`^image-\d\d(:\d+\.0)?(@sha256:[0-9a-f]{64})?$`)
	for _, img := range []string{str(app, "spec", "containers", 0, "image"), str(app, "spec", "initContainers", 0, "image"),
		str(app, "status", "containerStatuses", 0, "image"), str(app, "status", "containerStatuses", 0, "imageID"),
		str(db, "spec", "containers", 0, "image"), str(dns, "spec", "containers", 0, "image")} {
		if !imageRe.MatchString(img) {
			t.Errorf("image %q is not neutral", img)
		}
	}
	tag := strings.TrimPrefix(str(app, "spec", "containers", 0, "image"), "image-01:")
	if str(deploy, "metadata", "labels", "app.kubernetes.io/version") != tag ||
		!regexp.MustCompile(`"`+regexp.QuoteMeta(str(deploy, "metadata", "name"))+`-\d+\.0"`).MatchString(text) {
		t.Error("version or chart not replaced consistently")
	}
	for _, w := range []string{"k3s", "cattle", "rancher", "helm", "containerd", "ubuntu"} {
		if regexp.MustCompile(`(?i)(^|[^a-z0-9])` + w + `([^a-z0-9]|$)`).MatchString(text) {
			t.Errorf("platform word %q left in the output", w)
		}
	}
	check := newMapper()
	if n := check.leaks([]*input{{name: "x.json", out: []byte(`{"managed-by":"Helm"}`)}}); n["platform word"] != 1 {
		t.Error("self-check misses a platform word")
	}

	ctr := dig(app, "spec", "containers", 0)
	env := str(ctr, "env", 0, "name")
	secretName := str(app, "spec", "volumes", 0, "secret", "secretName")
	if !strings.HasPrefix(env, "SECRET_") || !strings.Contains(str(ctr, "args", 2), "$("+env+")") ||
		str(ctr, "env", 0, "valueFrom", "secretKeyRef", "name") != secretName {
		t.Error("secret environment variable not replaced consistently")
	}
	if str(ctr, "volumeMounts", 0, "name") != str(app, "spec", "volumes", 0, "name") ||
		!strings.HasPrefix(str(ctr, "volumeMounts", 0, "mountPath"), "/secrets/secret-") ||
		!strings.HasPrefix(str(ctr, "volumeMounts", 1, "mountPath"), "/configs/file-") ||
		str(ctr, "volumeMounts", 1, "subPath") != str(app, "spec", "volumes", 1, "configMap", "items", 0, "key") {
		t.Error("mounts not replaced consistently")
	}
	if str(ctr, "args", 1) != "--db-host="+str(db, "metadata", "ownerReferences", 0, "name") {
		t.Error("a name inside an argument differs from the object it names")
	}
	if !strings.HasPrefix(str(app, "spec", "initContainers", 0, "command", 2), "script-") ||
		str(app, "spec", "initContainers", 0, "command", 0) != "/bin/sh" {
		t.Error("script not replaced or plain command changed")
	}
	node := byKind["Node"][0]
	want := map[string]string{"kubeletVersion": "v1.0.0", "kubeProxyVersion": "v1.0.0", "containerRuntimeVersion": "runtime://1.0.0",
		"kernelVersion": "1.0.0", "osImage": "Linux", "architecture": "amd64", "operatingSystem": "linux"}
	for k, v := range want {
		if got := str(node, "status", "nodeInfo", k); got != v {
			t.Errorf("nodeInfo %s = %q, want %q", k, got, v)
		}
	}
	if id := str(app, "status", "containerStatuses", 0, "containerID"); !regexp.MustCompile(`^runtime://[0-9a-f]{64}$`).MatchString(id) {
		t.Errorf("container id %q not neutral", id)
	}
	if a := str(ctr, "args", 3); !regexp.MustCompile(`^--min-client=\d+\.0$`).MatchString(a) {
		t.Errorf("version in argument not replaced: %q", a)
	}
	check = newMapper()
	check.k8sVersion("v1.28.5+k3s1")
	check.k8sVersion("1.28.5")
	if n := check.leaks([]*input{{name: "x.json", out: []byte(`{"v":"v1.28.5+k3s1","ip":"10.1.28.5"}`)}}); n["version"] != 1 {
		t.Errorf("self-check counts %d surviving versions, want 1", n["version"])
	}
	if n := check.leaks([]*input{{name: "x.json", out: []byte(`{"ip":"10.1.28.5","fake":"1.0"}`)}}); n["version"] != 0 {
		t.Error("self-check takes an address for a version")
	}
	if p := str(ing, "spec", "rules", 0, "http", "paths", 0, "path"); !strings.HasPrefix(p, "/path-") {
		t.Errorf("ingress path %q kept", p)
	}
}
