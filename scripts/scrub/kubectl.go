package main

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

func set(ss ...string) map[string]bool {
	m := make(map[string]bool, len(ss))
	for _, s := range ss {
		m[s] = true
	}
	return m
}

var (
	// genericNames name nothing about the software that runs on a cluster;
	// they stay, and so do the Kubernetes system namespaces and objects.
	genericNames = set("kube-system", "kube-public", "kube-node-lease", "default", "kubernetes",
		"kube-root-ca.crt", "kube-dns", "default-scheduler", "system-cluster-critical", "system-node-critical",
		"http", "https", "http-metrics", "grpc", "tcp", "udp", "dns", "dns-tcp", "metrics", "health", "web",
		"api", "admin", "data", "config", "configs", "tmp", "temp", "cache", "logs", "log", "secret", "secrets",
		"tls", "certs", "cert", "main", "init", "server", "worker", "sidecar", "proxy", "storage", "backup",
		"database", "shared", "static", "media", "etc", "var", "usr", "bin", "lib", "local", "run", "home",
		"opt", "srv", "mnt", "dev", "proc", "sys", "yaml", "yml", "json", "conf", "toml", "ini", "txt", "env",
		"crt", "pem", "key", "kube", "system", "public", "node", "lease", "root", "true", "false",
		"values", "namespace", "labels", "annotations", "token", "ca.crt", "name", "uid")
	genericPaths      = set("/", "/tmp", "/dev/shm", "/var/run/secrets/kubernetes.io/serviceaccount", "/healthz", "/readyz", "/livez", "/health", "/ready", "/metrics", "/ping")
	genericLabelNames = set("app", "k8s-app", "name", "component", "release", "tier", "version", "instance",
		"part-of", "pod-template-hash", "controller-revision-hash", "job-name", "controller-uid", "pod-template-generation")
	keptLabelPrefixes = []string{"kubernetes.io", "k8s.io"}
	keptLabelValues   = set("true", "false", "linux", "windows", "amd64", "arm64", "arm",
		"Reconcile", "EnsureExists", "endpointslice-controller.k8s.io", "endpointslicemirroring-controller.k8s.io")
	// k8sKept fields hold Kubernetes enums, quantities, times and addresses;
	// they get the generic treatment, which only replaces addresses and ids.
	k8sKept = set("kind", "apiVersion", "protocol", "type", "terminationMessagePolicy", "terminationMessagePath",
		"imagePullPolicy", "drop", "add", "status", "reason", "lastTransitionTime", "creationTimestamp",
		"deletionTimestamp", "startedAt", "finishedAt", "startTime", "lastUpdateTime", "lastHeartbeatTime",
		"lastProbeTime", "resourceVersion", "restartPolicy", "recursiveReadOnly", "dnsPolicy", "operator",
		"whenUnsatisfiable", "medium", "effect", "sizeLimit", "memory", "cpu", "ephemeral-storage", "pods",
		"scheme", "qosClass", "preemptionPolicy", "phase", "pathType", "sessionAffinity", "ipFamilyPolicy",
		"ipFamilies", "internalTrafficPolicy", "externalTrafficPolicy", "addressType", "whenScaled",
		"whenDeleted", "podManagementPolicy", "maxSurge", "maxUnavailable", "partition", "fieldPath",
		"mountPropagation", "procMount", "architecture", "operatingSystem", "uid", "machineID", "systemUUID",
		"bootID", "address", "addresses", "ip", "hostIP", "podIP", "clusterIP", "clusterIPs", "externalIPs",
		"loadBalancerIP", "podCIDR", "podCIDRs", "divisor", "resource")
	// nodeInfo names the platform and its versions; each gets one neutral value.
	nodeInfoFakes = map[string]string{"kubeletVersion": "v1.0.0", "kubeProxyVersion": "v1.0.0",
		"containerRuntimeVersion": "runtime://1.0.0", "kernelVersion": "1.0.0", "osImage": "Linux"}
	k8sNameKeys = set("name", "generateName", "namespace", "serviceAccountName", "serviceAccount", "claimName",
		"secretName", "serviceName", "subdomain", "priorityClassName", "schedulerName", "ingressClassName",
		"storageClassName", "volumeName", "containerName", "updateRevision", "currentRevision", "targetPort", "port")
	labelKeyFields = set("topologyKey", "matchLabelKeys", "mismatchLabelKeys")
	hashChars      = "bcdfghjklmnpqrstvwxz2456789"
	digitsRe       = regexp.MustCompile(`^[0-9]+$`)
	hexRe          = regexp.MustCompile(`^[0-9a-f]{8,}$`)
	wordRe         = regexp.MustCompile(`[A-Za-z0-9]+`)
	versionRe      = regexp.MustCompile(`v?[0-9]+\.[0-9]+\.[0-9]+(?:[-+][0-9A-Za-z][0-9A-Za-z.+-]*)?`)
	platformRe     = regexp.MustCompile(`(?i)(?:^|[^A-Za-z0-9])(?:k3s|cattle|rancher|helm|containerd|ubuntu)(?:[^A-Za-z0-9]|$)`)
	distroRe       = regexp.MustCompile(`(?i)\b(?:ubuntu|debian|alpine|centos|fedora|rocky|almalinux|opensuse|sles|rhel)\b(?:[ _/:-]*v?[0-9]+(?:\.[0-9]+)*)?(?:\s+lts\b)?`)
)

func isK8sObject(n *jnode) bool {
	return n.kind == 'o' && n.strOf("apiVersion") != "" && n.strOf("kind") != ""
}

// hashLike reports a suffix Kubernetes generates for a name: a number such
// as a StatefulSet ordinal, or a pod-template or random suffix.
func hashLike(s string) bool {
	if digitsRe.MatchString(s) {
		return true
	}
	if len(s) < 5 || len(s) > 10 {
		return false
	}
	for i := 0; i < len(s); i++ {
		if !strings.ContainsRune(hashChars, rune(s[i])) {
			return false
		}
	}
	return true
}

// k8sName replaces an object, namespace, container, port or volume name.
// Suffixes Kubernetes generates stay, so a pod still shows which replica
// set and deployment it came from.
func (m *Mapper) k8sName(s string) string {
	if s == "" || digitsRe.MatchString(s) || genericNames[strings.ToLower(s)] {
		return s
	}
	if t := strings.TrimSuffix(s, "-"); t != s {
		return m.k8sName(t) + "-"
	}
	parts := strings.Split(s, "-")
	n := len(parts)
	for n > 1 && hashLike(parts[n-1]) {
		n--
	}
	base, suffix := strings.Join(parts[:n], "-"), strings.Join(parts[n:], "-")
	if suffix != "" {
		suffix = "-" + suffix
	}
	if genericNames[strings.ToLower(base)] {
		return s
	}
	out := m.fake("k8s name", base, format("app-%02d")) + suffix
	m.k8sFull[strings.ToLower(s)] = out
	return out
}

func (m *Mapper) k8sVersion(v string) string {
	if v == "" || v == "latest" {
		return v
	}
	return m.fake("version", v, format("%d.0"))
}

// k8sImage drops the registry and replaces repository, tag and digest:
// docker.io/vendor/app:1.2@sha256:… becomes image-03:1.0@sha256:….
func (m *Mapper) k8sImage(s string) string {
	if _, rest, ok := strings.Cut(s, "://"); ok {
		s = rest
	}
	if algo, hex, ok := strings.Cut(s, ":"); ok && algo == "sha256" && !strings.Contains(hex, "/") {
		return "sha256:" + m.fake("digest", hex, format("%064x"))
	}
	ref, digest, _ := strings.Cut(s, "@")
	repo, tag := ref, ""
	if i := strings.LastIndex(ref, ":"); i > strings.LastIndex(ref, "/") {
		repo, tag = ref[:i], ref[i+1:]
	}
	if first, rest, ok := strings.Cut(repo, "/"); ok && (strings.ContainsAny(first, ".:") || first == "localhost") {
		repo = rest
	}
	out := ""
	if repo != "" {
		out = m.fake("image", repo, format("image-%02d"))
	}
	if tag != "" {
		out += ":" + m.k8sVersion(tag)
	}
	if algo, hex, ok := strings.Cut(digest, ":"); ok {
		out += "@" + algo + ":" + m.fake("digest", hex, format("%064x"))
	}
	return out
}

func (m *Mapper) k8sLabelKey(k string) string {
	prefix, _, ok := strings.Cut(k, "/")
	if !ok {
		if genericLabelNames[k] {
			return k
		}
		return m.fake("label key", k, format("label-%02d"))
	}
	for _, p := range keptLabelPrefixes {
		if prefix == p || strings.HasSuffix(prefix, "."+p) {
			return k
		}
	}
	return m.fake("label key", k, format("example.test/label-%02d"))
}

func (m *Mapper) k8sLabelValue(key, s string) string {
	switch {
	case s == "" || digitsRe.MatchString(s) || keptLabelValues[s] || hexRe.MatchString(s):
		return s
	case key == "kubernetes.io/hostname":
		return m.MapHost(s)
	case key == "app.kubernetes.io/version" || key == "version":
		return m.k8sVersion(s)
	case strings.HasSuffix(key, "/chart"):
		if i := strings.LastIndex(s, "-"); i > 0 && i+1 < len(s) && s[i+1] >= '0' && s[i+1] <= '9' {
			return m.k8sName(s[:i]) + "-" + m.k8sVersion(s[i+1:])
		}
	}
	if r, ok := m.mapWhole(s, true); ok {
		return r
	}
	return m.k8sName(s)
}

func (m *Mapper) k8sEnv(s string) string {
	return m.fake("env", s, func(n int) string {
		if secretWordRe.MatchString(s) || strings.Contains(strings.ToLower(s), "token") {
			return fmt.Sprintf("SECRET_%02d", n)
		}
		return fmt.Sprintf("ENV_%02d", n)
	})
}

func (m *Mapper) k8sMount(s, volKind string) string {
	if genericPaths[s] {
		return s
	}
	return m.fake("mount path", s, func(n int) string {
		switch volKind {
		case "secret":
			return fmt.Sprintf("/secrets/secret-%02d", n)
		case "configMap":
			return fmt.Sprintf("/configs/file-%02d", n)
		}
		return fmt.Sprintf("/volumes/path-%02d", n)
	})
}

func (m *Mapper) k8sFile(s string) string {
	if genericNames[strings.ToLower(s)] {
		return s
	}
	return m.fake("file", s, format("file-%02d"))
}

func (m *Mapper) k8sURLPath(s string) string {
	if genericPaths[s] {
		return s
	}
	return m.fake("url path", s, format("/path-%02d"))
}

// k8sContext is what a string in a Kubernetes object needs to know about
// the objects around it.
type k8sContext struct {
	kind     string
	vols     map[string]string
	volKind  string
	labelKey string
}

func volumeKinds(spec *jnode) map[string]string {
	out := map[string]string{}
	if vs := spec.get("volumes"); vs != nil {
		for _, v := range vs.vals {
			for _, k := range v.keys {
				if k != "name" {
					out[v.strOf("name")] = k
				}
			}
		}
	}
	return out
}

// walkK8s visits a Kubernetes object. The first run (apply false) only
// hands out the fake names, so that walkK8s with apply can replace them in
// free text, such as container arguments, wherever they occur.
func (m *Mapper) walkK8s(n *jnode, path []string, c k8sContext, apply bool) {
	switch n.kind {
	case 'o':
		if n.get("kind") != nil && n.get("metadata") != nil {
			c.kind = n.strOf("kind")
		}
		if n.get("containers") != nil {
			c.vols = volumeKinds(n)
		}
		if n.get("mountPath") != nil {
			c.volKind = c.vols[n.strOf("name")]
		}
		if n.get("operator") != nil && n.get("key") != nil {
			c.labelKey = n.strOf("key")
		}
		if apply && last(path, 0) == "metadata" {
			keys, vals := n.keys[:0:0], n.vals[:0:0]
			for i, k := range n.keys {
				if dropMetadata[k] {
					m.counts["kubernetes metadata fields dropped"]++
					continue
				}
				keys, vals = append(keys, k), append(vals, n.vals[i])
			}
			n.keys, n.vals = keys, vals
		}
		for i, k := range n.keys {
			v := n.vals[i]
			key := k
			if labelParents[last(path, 0)] && v.kind == 's' {
				key = m.k8sLabelKey(k)
				c.labelKey = k
			} else if r, ok := m.mapWhole(k, false); ok {
				key = r
			} else if apply {
				key = m.replaceHosts(k)
			}
			m.walkK8s(v, append(path, k), c, apply)
			if apply {
				n.keys[i] = key
			}
		}
	case 'a':
		for _, v := range n.vals {
			m.walkK8s(v, path, c, apply)
		}
	case 's':
		if f, ok := nodeInfoFakes[last(path, 0)]; ok && last(path, 1) == "nodeInfo" {
			if apply {
				m.noteReal("version", n.str, f)
				n.str = f
			}
			return
		}
		if !apply {
			m.replaceVersions(n.str)
		}
		r, free := m.k8sString(path, n.str, c)
		if free {
			if !apply {
				return
			}
			r = m.k8sText(n.str)
		}
		if apply {
			n.str = m.replacePlatform(m.replaceVersions(r))
		}
	}
}

// platformWords name the Kubernetes distribution and its tools; the
// self-check refuses output that still holds one of them.
var platformWords = []string{"k3s", "cattle", "rancher", "helm", "containerd", "ubuntu"}

// replacePlatform replaces platform words that are left in text no map
// covers, such as a word inside a message.
func (m *Mapper) replacePlatform(s string) string {
	for platformRe.MatchString(s) {
		ix := platformRe.FindStringIndex(s)
		i, j := ix[0], ix[1]
		for i < j && !isAlnum(s[i]) {
			i++
		}
		for j > i && !isAlnum(s[j-1]) {
			j--
		}
		s = s[:i] + "platform" + s[j:]
	}
	return s
}

// replaceVersions sends every version-shaped part of s, such as v1.28.5+k3s1,
// through the version map, and replaces distribution names with their
// release by linux. Addresses are not versions: a match that continues
// with a dot and a digit is part of one.
func (m *Mapper) replaceVersions(s string) string {
	s = distroRe.ReplaceAllString(s, "linux")
	var b strings.Builder
	last := 0
	for _, ix := range versionRe.FindAllStringIndex(s, -1) {
		i, j := ix[0], ix[1]
		if i > 0 && (isAlnum(s[i-1]) || s[i-1] == '.') || j < len(s) && (isAlnum(s[j]) || s[j] == '.') {
			continue
		}
		v := s[i:j]
		if m.fakeSet[strings.ToLower(v)] {
			continue
		}
		b.WriteString(s[last:i])
		b.WriteString(m.k8sVersion(v))
		last = j
	}
	if last == 0 {
		return s
	}
	b.WriteString(s[last:])
	return b.String()
}

// k8sString replaces s by the role its field gives it. free reports text
// that names no single thing and is searched for known names instead.
func (m *Mapper) k8sString(path []string, s string, c k8sContext) (r string, free bool) {
	if s == "" {
		return s, false
	}
	key, parent := last(path, 0), last(path, 1)
	switch {
	case labelParents[parent]:
		return m.k8sLabelValue(key, s), false
	case key == "values" && parent == "matchExpressions":
		return m.k8sLabelValue(c.labelKey, s), false
	case key == "key" && (parent == "matchExpressions" || parent == "tolerations" || parent == "matchFields"),
		labelKeyFields[key]:
		return m.k8sLabelKey(s), false
	case parent == "env" && key == "value":
		return m.scrubJSONString(path, s), false
	case parent == "env" && key == "name":
		return m.k8sEnv(s), false
	case key == "name" && parent == "metadata" && c.kind == "Node":
		return m.MapHost(s), false
	case key == "hostname" && parent == "spec" && c.kind != "Node":
		return m.k8sName(s), false
	case hostKeys[normKey(key)]:
		return m.MapHost(s), false
	case key == "containerID":
		if _, id, ok := strings.Cut(s, "://"); ok {
			return "runtime://" + m.fake("container id", id, format("%064x")), false
		}
		return m.fake("container id", s, format("%064x")), false
	case key == "providerID":
		_, id, _ := strings.Cut(s, "://")
		return "fake://" + m.MapHost(id), false
	case key == "image" || key == "imageID" || key == "names" && has(path, "images"):
		return m.k8sImage(s), false
	case key == "mountPath":
		return m.k8sMount(s, c.volKind), false
	case key == "path" && parent == "hostPath", key == "workingDir":
		return m.k8sMount(s, ""), false
	case key == "subPath" || key == "subPathExpr", (key == "key" || key == "path") && parent == "items",
		key == "key" && (parent == "secretKeyRef" || parent == "configMapKeyRef"):
		return m.k8sFile(s), false
	case key == "path":
		return m.k8sURLPath(s), false
	case k8sNameKeys[key]:
		if r, ok := m.mapWhole(s, true); ok {
			return r, false
		}
		return m.k8sName(s), false
	case k8sKept[key] || strings.HasPrefix(key, "hugepages-"):
		return m.scrubJSONString(path, s), false
	}
	return s, true
}

// k8sText replaces known names inside free text. A multi-line script is
// replaced as a whole: its words cannot be told apart reliably.
func (m *Mapper) k8sText(s string) string {
	if strings.Contains(s, "\n") {
		return m.fake("script", s, format("script-%02d"))
	}
	return m.scrubText(m.replaceK8s(s), true)
}

type dictEntry struct {
	fake  string
	class byte // w word, e environment variable, p path, h host, d domain
}

// buildK8sDict collects every real name the Kubernetes objects gave a fake,
// and the words in them, for replaceK8s. Host names win over application
// names of the same spelling, so a node keeps one fake name everywhere.
func (m *Mapper) buildK8sDict() {
	d := map[string]dictEntry{}
	addWords := func(s string) {
		for _, w := range wordRe.FindAllString(strings.ToLower(s), -1) {
			if len(w) >= 3 && !genericNames[w] && !hashLike(w) && !digitsRe.MatchString(w) {
				d[w] = dictEntry{m.fake("word", w, format("word-%02d")), 'w'}
			}
		}
	}
	kinds := []struct {
		kind  string
		class byte
	}{{"k8s name", 'w'}, {"image", 'w'}, {"file", 'w'}, {"label key", 'w'}, {"env", 'e'}, {"mount path", 'p'}, {"url path", 'p'}}
	var reals []string
	for _, k := range kinds {
		for r := range m.fakes[k.kind] {
			reals = append(reals, r)
		}
	}
	sort.Strings(reals)
	for _, r := range reals {
		addWords(r)
	}
	for _, k := range kinds {
		for r, f := range m.fakes[k.kind] {
			d[r] = dictEntry{f, k.class}
		}
	}
	for r, f := range m.k8sFull {
		d[r] = dictEntry{f, 'w'}
	}
	for r, f := range m.fakes["version"] {
		if len(r) >= 3 && strings.ContainsAny(r, ".abcdefghijklmnopqrstuvwxyz") {
			d[r] = dictEntry{f, 'w'}
		}
	}
	for h := range m.hosts {
		if len(h) >= 3 {
			d[h] = dictEntry{class: 'h'}
		}
	}
	for dom := range m.domains {
		d[dom] = dictEntry{class: 'd'}
	}
	lens := map[int]bool{}
	for r := range d {
		lens[len(r)] = true
	}
	m.k8sLens = m.k8sLens[:0]
	for l := range lens {
		m.k8sLens = append(m.k8sLens, l)
	}
	sort.Sort(sort.Reverse(sort.IntSlice(m.k8sLens)))
	m.k8sDict = d
}

func isEnvChar(c byte) bool  { return isAlnum(c) || c == '_' }
func isPathChar(c byte) bool { return isAlnum(c) || c == '_' || c == '.' || c == '-' }

func (e dictEntry) fits(s string, i, j int) bool {
	inside := isAlnum
	switch e.class {
	case 'e':
		inside = isEnvChar
	case 'p':
		if s[i] != '/' || i > 0 && (isPathChar(s[i-1]) || s[i-1] == '/') {
			return false
		}
		return j == len(s) || !isPathChar(s[j])
	}
	return (i == 0 || !inside(s[i-1])) && (j == len(s) || !inside(s[j]))
}

// replaceK8s replaces every name from buildK8sDict in s, the longest first.
func (m *Mapper) replaceK8s(s string) string {
	if len(m.k8sDict) == 0 {
		return s
	}
	low := asciiLower(s)
	var b strings.Builder
	last := 0
	for i := 0; i < len(s); i++ {
		if i > 0 && isAlnum(s[i-1]) && isAlnum(s[i]) {
			continue
		}
		for _, l := range m.k8sLens {
			j := i + l
			if j > len(s) {
				continue
			}
			e, ok := m.k8sDict[low[i:j]]
			if !ok || !e.fits(s, i, j) {
				continue
			}
			r := e.fake
			switch e.class {
			case 'h':
				r = m.MapHost(low[i:j])
			case 'd':
				r = m.MapDomain(low[i:j])
			}
			b.WriteString(s[last:i])
			b.WriteString(r)
			last = j
			i = j - 1
			break
		}
	}
	if last == 0 {
		return s
	}
	b.WriteString(s[last:])
	return b.String()
}
