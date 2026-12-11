// Package kubectl imports the JSON output of
//
//	kubectl get nodes,deployments,statefulsets,daemonsets,replicasets,pods,services,endpointslices,ingresses,networkpolicies -A -o json
//
// into a fragment of observed values: each Kubernetes node as a k8s-node,
// each Deployment, StatefulSet and DaemonSet as a k8s-workload, each
// Service as a k8s-service and each Ingress as a k8s-ingress.
//
// The values are observed because kubectl reports what the cluster's API
// server holds.
//
// Pods change names with every rollout and restart, so they become no
// elements of their own: a pod is folded into the workload that controls
// it, through its ReplicaSet for a Deployment. A pod without a controller,
// and a static pod, whose controller is its Node, becomes a k8s-workload
// of kind Pod. Pods of Jobs, pods of controllers the importer does not
// know and pods that have finished are left out. ReplicaSets become no
// elements either.
// A workload carries its replica count and the addresses of its pods,
// sorted, so that neither changes when pods are only replaced, and rides
// over every k8s-node one of its pods runs on. A k8s-node carries its
// internal and external addresses and its pod CIDRs.
//
// Other kinds in the list, such as Jobs, CronJobs, Secrets and ConfigMaps,
// are ignored.
//
// kubectl output does not name its cluster, so the importer is an
// importer.HostImporter: the caller supplies the cluster's name to
// ImportHost, and it becomes the attribute cluster of every element, so
// that two clusters with the same namespaces stay apart.
package kubectl

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/netip"
	"slices"
	"strconv"
	"strings"

	"github.com/praetorianer777/netmap/internal/graph"
	"github.com/praetorianer777/netmap/internal/importer"
)

// Name is the name the importer registers under.
const Name = "kubectl"

// detected is the confidence Detect gives kubectl output: high, but below
// Certain, because another JSON document could have the same shape.
const detected importer.Confidence = 0.9

// ErrInvalid reports input that is not valid `kubectl get -o json` output.
var ErrInvalid = errors.New("invalid kubectl output")

// Kinds of k8s-workload, the values of its attribute "kind".
const (
	KindDeployment  = "Deployment"
	KindStatefulSet = "StatefulSet"
	KindDaemonSet   = "DaemonSet"
	KindPod         = "Pod"
)

const (
	kindNode          = "Node"
	kindReplicaSet    = "ReplicaSet"
	kindService       = "Service"
	kindEndpointSlice = "EndpointSlice"
	kindIngress       = "Ingress"
	kindNetworkPolicy = "NetworkPolicy"
)

var known = map[string]bool{
	kindNode: true, KindDeployment: true, KindStatefulSet: true, KindDaemonSet: true,
	kindReplicaSet: true, KindPod: true, kindService: true, kindEndpointSlice: true,
	kindIngress: true, kindNetworkPolicy: true,
}

// Importer reads the JSON output of `kubectl get -o json`. Its zero value
// is ready to use.
type Importer struct{}

func init() {
	if err := importer.Register(Importer{}); err != nil {
		panic(err)
	}
}

// Name returns "kubectl".
func (Importer) Name() string { return Name }

// Detect reports high confidence for a JSON object of a List kind whose
// items include one of the kinds the importer reads, and None for anything
// else.
func (Importer) Detect(input []byte) importer.Confidence {
	trimmed := bytes.TrimSpace(input)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return importer.None
	}
	var l struct {
		Kind  string `json:"kind"`
		Items []struct {
			APIVersion string `json:"apiVersion"`
			Kind       string `json:"kind"`
		} `json:"items"`
	}
	if err := json.Unmarshal(trimmed, &l); err != nil || !strings.HasSuffix(l.Kind, "List") {
		return importer.None
	}
	for _, it := range l.Items {
		if it.APIVersion != "" && known[it.Kind] {
			return detected
		}
	}
	return importer.None
}

type objectMeta struct {
	Name            string            `json:"name"`
	Namespace       string            `json:"namespace"`
	Labels          map[string]string `json:"labels"`
	OwnerReferences []ownerRef        `json:"ownerReferences"`
}

type ownerRef struct {
	Kind       string `json:"kind"`
	Name       string `json:"name"`
	Controller *bool  `json:"controller"`
}

func (m objectMeta) controller() *ownerRef {
	for i, r := range m.OwnerReferences {
		if r.Controller != nil && *r.Controller {
			return &m.OwnerReferences[i]
		}
	}
	return nil
}

type node struct {
	Metadata objectMeta `json:"metadata"`
	Spec     struct {
		PodCIDR  string   `json:"podCIDR"`
		PodCIDRs []string `json:"podCIDRs"`
	} `json:"spec"`
	Status struct {
		Addresses []struct {
			Type    string `json:"type"`
			Address string `json:"address"`
		} `json:"addresses"`
	} `json:"status"`
}

type workload struct {
	Metadata objectMeta `json:"metadata"`
	Spec     struct {
		Replicas *int64 `json:"replicas"`
	} `json:"spec"`
	Status struct {
		DesiredNumberScheduled *int64 `json:"desiredNumberScheduled"`
	} `json:"status"`
}

type pod struct {
	Metadata objectMeta `json:"metadata"`
	Spec     struct {
		NodeName string `json:"nodeName"`
	} `json:"spec"`
	Status struct {
		Phase  string `json:"phase"`
		PodIP  string `json:"podIP"`
		PodIPs []struct {
			IP string `json:"ip"`
		} `json:"podIPs"`
	} `json:"status"`
}

func (p pod) ips() []string {
	if len(p.Status.PodIPs) == 0 && p.Status.PodIP != "" {
		return []string{p.Status.PodIP}
	}
	var out []string
	for _, ip := range p.Status.PodIPs {
		if ip.IP != "" {
			out = append(out, ip.IP)
		}
	}
	return out
}

// replicas is the number of pods the workload asks for: spec.replicas,
// which the API server defaults to 1, for a Deployment or StatefulSet, and
// the number of nodes it should run on for a DaemonSet.
func (w *workload) replicas(kind string) (int64, bool) {
	switch {
	case w == nil:
		return 0, false
	case kind == KindDaemonSet && w.Status.DesiredNumberScheduled != nil:
		return *w.Status.DesiredNumberScheduled, true
	case kind == KindDaemonSet:
		return 0, false
	case w.Spec.Replicas != nil:
		return *w.Spec.Replicas, true
	}
	return 1, true
}

type service struct {
	Metadata objectMeta `json:"metadata"`
}

type ingress struct {
	Metadata objectMeta `json:"metadata"`
}

type workloadKey struct {
	namespace, kind, name string
}

func (k workloadKey) id() graph.ID {
	return graph.ID("k8s-workload:" + k.namespace + "/" + k.kind + "/" + k.name)
}

func compareKeys(a, b workloadKey) int {
	return cmp.Or(cmp.Compare(a.namespace, b.namespace), cmp.Compare(a.kind, b.kind), cmp.Compare(a.name, b.name))
}

type cluster struct {
	nodes       []node
	workloads   map[workloadKey]*workload
	replicaSets map[[2]string]workload
	pods        []pod
	services    []service
	ingresses   []ingress
}

func parse(input []byte) (*cluster, error) {
	var l struct {
		Kind  string            `json:"kind"`
		Items []json.RawMessage `json:"items"`
	}
	if err := json.Unmarshal(input, &l); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	if !strings.HasSuffix(l.Kind, "List") {
		return nil, fmt.Errorf("%w: kind %q is no List", ErrInvalid, l.Kind)
	}
	c := &cluster{workloads: map[workloadKey]*workload{}, replicaSets: map[[2]string]workload{}}
	for i, raw := range l.Items {
		var head struct {
			Kind     string      `json:"kind"`
			Metadata *objectMeta `json:"metadata"`
		}
		if err := json.Unmarshal(raw, &head); err != nil {
			return nil, fmt.Errorf("%w: item %d: %w", ErrInvalid, i, err)
		}
		if head.Kind == "" {
			return nil, fmt.Errorf("%w: item %d has no kind", ErrInvalid, i)
		}
		if !known[head.Kind] {
			continue
		}
		if head.Metadata == nil || head.Metadata.Name == "" {
			return nil, fmt.Errorf("%w: item %d (%s) has no name", ErrInvalid, i, head.Kind)
		}
		if head.Kind != kindNode && head.Metadata.Namespace == "" {
			return nil, fmt.Errorf("%w: %s %q has no namespace", ErrInvalid, head.Kind, head.Metadata.Name)
		}
		var err error
		switch head.Kind {
		case kindNode:
			c.nodes, err = decodeInto(raw, c.nodes)
		case KindDeployment, KindStatefulSet, KindDaemonSet:
			var w workload
			if err = json.Unmarshal(raw, &w); err == nil {
				c.workloads[workloadKey{w.Metadata.Namespace, head.Kind, w.Metadata.Name}] = &w
			}
		case kindReplicaSet:
			var w workload
			if err = json.Unmarshal(raw, &w); err == nil {
				c.replicaSets[[2]string{w.Metadata.Namespace, w.Metadata.Name}] = w
			}
		case KindPod:
			c.pods, err = decodeInto(raw, c.pods)
		case kindService:
			c.services, err = decodeInto(raw, c.services)
		case kindIngress:
			c.ingresses, err = decodeInto(raw, c.ingresses)
		}
		if err != nil {
			return nil, fmt.Errorf("%w: %s %q: %w", ErrInvalid, head.Kind, head.Metadata.Name, err)
		}
	}
	return c, nil
}

func decodeInto[T any](raw json.RawMessage, list []T) ([]T, error) {
	var v T
	if err := json.Unmarshal(raw, &v); err != nil {
		return list, err
	}
	return append(list, v), nil
}

// workloadOf names the workload a pod is folded into, and false for a pod
// that is left out.
func (c *cluster) workloadOf(p pod) (workloadKey, bool) {
	ns := p.Metadata.Namespace
	ref := p.Metadata.controller()
	if ref == nil || ref.Kind == kindNode {
		return workloadKey{ns, KindPod, p.Metadata.Name}, true
	}
	switch ref.Kind {
	case KindStatefulSet, KindDaemonSet:
		return workloadKey{ns, ref.Kind, ref.Name}, true
	case kindReplicaSet:
		if rs, ok := c.replicaSets[[2]string{ns, ref.Name}]; ok {
			if d := rs.Metadata.controller(); d != nil && d.Kind == KindDeployment {
				return workloadKey{ns, KindDeployment, d.Name}, true
			}
			return workloadKey{}, false
		}
		if hash := p.Metadata.Labels["pod-template-hash"]; hash != "" {
			if name, ok := strings.CutSuffix(ref.Name, "-"+hash); ok && name != "" {
				return workloadKey{ns, KindDeployment, name}, true
			}
		}
	}
	return workloadKey{}, false
}

type builder struct {
	source, cluster string
	frag            importer.Fragment
	seen            map[graph.ID]bool
}

func (b *builder) add(n importer.NodeEntry) {
	if b.seen[n.Node.ID] {
		return
	}
	b.seen[n.Node.ID] = true
	b.frag.Nodes = append(b.frag.Nodes, n)
}

func (b *builder) value(name, v string) graph.AttrValue {
	return graph.AttrValue{Name: name, State: graph.Observed, Value: v, Source: b.source}
}

// Import turns kubectl output into a fragment whose values are all
// observed and carry source; see the package documentation for the
// mapping. Because the output does not name its cluster, it returns an
// error wrapping importer.ErrHostNeeded for every valid input; use
// ImportHost.
func (imp Importer) Import(input []byte, source string) (importer.Fragment, error) {
	return imp.ImportHost(input, source, "")
}

// ImportHost turns kubectl output of the cluster named clusterName into a
// fragment. It returns an error wrapping ErrInvalid when input is not a
// JSON object of a List kind, an item has no kind, or an item of a kind
// the importer reads has no name, no namespace where it needs one, or
// fields of the wrong JSON type, and else importer.ErrHostNeeded when
// clusterName is empty.
func (Importer) ImportHost(input []byte, source, clusterName string) (importer.Fragment, error) {
	c, err := parse(input)
	if err != nil {
		return importer.Fragment{}, err
	}
	if clusterName == "" {
		return importer.Fragment{}, fmt.Errorf("kubectl output does not name its cluster: %w", importer.ErrHostNeeded)
	}
	b := &builder{source: source, cluster: clusterName, seen: map[graph.ID]bool{}}
	b.build(c)
	return b.frag, nil
}

func (b *builder) build(c *cluster) {
	for _, n := range slices.SortedFunc(slices.Values(c.nodes), func(x, y node) int {
		return cmp.Compare(x.Metadata.Name, y.Metadata.Name)
	}) {
		attrs := []graph.AttrValue{b.value("cluster", b.cluster), b.value("name", n.Metadata.Name)}
		var addrs []string
		for _, a := range n.Status.Addresses {
			if a.Type == "InternalIP" || a.Type == "ExternalIP" {
				addrs = append(addrs, a.Address)
			}
		}
		if v := sortedList(addrs); v != "" {
			attrs = append(attrs, b.value("addresses", v))
		}
		cidrs := n.Spec.PodCIDRs
		if len(cidrs) == 0 && n.Spec.PodCIDR != "" {
			cidrs = []string{n.Spec.PodCIDR}
		}
		if v := sortedList(cidrs); v != "" {
			attrs = append(attrs, b.value("pod-cidrs", v))
		}
		b.add(importer.NodeEntry{Node: b.k8sNode(n.Metadata.Name), Attrs: attrs})
	}

	pods := map[workloadKey][]pod{}
	for k := range c.workloads {
		pods[k] = nil
	}
	for _, p := range c.pods {
		if p.Status.Phase == "Succeeded" || p.Status.Phase == "Failed" {
			continue
		}
		if k, ok := c.workloadOf(p); ok {
			pods[k] = append(pods[k], p)
		}
	}
	for _, k := range slices.SortedFunc(maps.Keys(pods), compareKeys) {
		attrs := []graph.AttrValue{
			b.value("cluster", b.cluster),
			b.value("namespace", k.namespace),
			b.value("kind", k.kind),
			b.value("name", k.name),
		}
		if k.kind == KindPod {
			attrs = append(attrs, b.value("replicas", "1"))
		} else if n, ok := c.workloads[k].replicas(k.kind); ok {
			attrs = append(attrs, b.value("replicas", strconv.FormatInt(n, 10)))
		}
		if ips := podIPs(pods[k]); ips != "" {
			attrs = append(attrs, b.value("pod-ips", ips))
		}
		b.add(importer.NodeEntry{
			Node:  graph.Node{ID: k.id(), Type: "k8s-workload", Layer: graph.Overlay},
			Attrs: attrs,
		})
		on := map[string]bool{}
		for _, p := range pods[k] {
			if p.Spec.NodeName != "" {
				on[p.Spec.NodeName] = true
			}
		}
		for _, name := range slices.Sorted(maps.Keys(on)) {
			lower := b.k8sNode(name)
			b.add(importer.NodeEntry{Node: lower, Attrs: []graph.AttrValue{b.value("cluster", b.cluster), b.value("name", name)}})
			b.frag.RidesOver = append(b.frag.RidesOver, importer.RidesOver{Upper: k.id(), Lower: lower.ID})
		}
	}

	for _, s := range sortByName(c.services, func(s service) objectMeta { return s.Metadata }) {
		b.namespaced("k8s-service", s.Metadata)
	}
	for _, in := range sortByName(c.ingresses, func(in ingress) objectMeta { return in.Metadata }) {
		b.namespaced("k8s-ingress", in.Metadata)
	}
}

func (b *builder) k8sNode(name string) graph.Node {
	return graph.Node{ID: graph.ID("k8s-node:" + name), Type: "k8s-node", Layer: graph.L3}
}

// podIPs lists the addresses of pods sorted and without repeats, so that
// the value does not change when pods only change names or order.
func podIPs(pods []pod) string {
	var ips []string
	for _, p := range pods {
		ips = append(ips, p.ips()...)
	}
	return sortedList(ips)
}

// sortedList joins values, sorted and without repeats, with listSep.
// Addresses and prefixes sort by value, before anything else.
func sortedList(values []string) string {
	type entry struct {
		prefix netip.Prefix
		ok     bool
		s      string
	}
	entries := make([]entry, 0, len(values))
	for _, v := range values {
		if a, err := netip.ParseAddr(v); err == nil {
			entries = append(entries, entry{netip.PrefixFrom(a, a.BitLen()), true, a.String()})
		} else if p, err := netip.ParsePrefix(v); err == nil {
			entries = append(entries, entry{p, true, p.String()})
		} else if v != "" {
			entries = append(entries, entry{s: v})
		}
	}
	slices.SortFunc(entries, func(x, y entry) int {
		switch {
		case x.ok && y.ok:
			return cmp.Or(x.prefix.Addr().Compare(y.prefix.Addr()), cmp.Compare(x.prefix.Bits(), y.prefix.Bits()))
		case x.ok != y.ok:
			if x.ok {
				return -1
			}
			return 1
		}
		return cmp.Compare(x.s, y.s)
	})
	out := make([]string, 0, len(entries))
	for _, e := range entries {
		if len(out) == 0 || out[len(out)-1] != e.s {
			out = append(out, e.s)
		}
	}
	return strings.Join(out, listSep)
}

// listSep separates the entries of an attribute that holds a list.
const listSep = ", "

func (b *builder) namespaced(typ string, m objectMeta) {
	b.add(importer.NodeEntry{
		Node: graph.Node{ID: graph.ID(typ + ":" + m.Namespace + "/" + m.Name), Type: typ, Layer: graph.Overlay},
		Attrs: []graph.AttrValue{
			b.value("cluster", b.cluster),
			b.value("namespace", m.Namespace),
			b.value("name", m.Name),
		},
	})
}

func sortByName[T any](list []T, meta func(T) objectMeta) []T {
	return slices.SortedFunc(slices.Values(list), func(x, y T) int {
		a, b := meta(x), meta(y)
		return cmp.Or(cmp.Compare(a.Namespace, b.Namespace), cmp.Compare(a.Name, b.Name))
	})
}

// Kind names the kinds of object input lists that the importer reads,
// lower case, sorted and joined by "+", such as "node+pod+service", so
// that `kubectl get nodes -o json` and `kubectl get pods -A -o json` of
// one cluster are different kinds of input. It returns "list" when input
// lists none of them.
func (Importer) Kind(input []byte) string {
	var l struct {
		Items []struct {
			Kind string `json:"kind"`
		} `json:"items"`
	}
	_ = json.Unmarshal(bytes.TrimSpace(input), &l)
	var kinds []string
	for _, it := range l.Items {
		if k := strings.ToLower(it.Kind); known[it.Kind] && !slices.Contains(kinds, k) {
			kinds = append(kinds, k)
		}
	}
	if len(kinds) == 0 {
		return "list"
	}
	slices.Sort(kinds)
	return strings.Join(kinds, "+")
}
