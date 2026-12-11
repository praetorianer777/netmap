package kubectl_test

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/praetorianer777/netmap/internal/graph"
	"github.com/praetorianer777/netmap/internal/merge"
	"github.com/praetorianer777/netmap/internal/req"
)

func TestKubectlReimportReplacedPodsNoChange(t *testing.T) {
	req.Verifies(t, "NETMAP-R122")

	reg := builtin(t)
	input := readFile(t, fixture)
	renamed := strings.NewReplacer(
		"7d9f8c6b5", "5c6d7e8f9",
		"6b8c4d2f1", "7d9f8c6b5",
		"x4k2p", "t6y1u",
		"q8z7m", "h2j5d",
		"r7n2w", "f4g8k",
		"m3k9t", "w1e3r",
		"b5v8c", "n6m2b",
		"web-h7x2q", "web-a1s2d",
		"db-p9w4n", "db-k7l8j",
		"shop-lb-c3m8v", "shop-lb-v5b6n",
		`"resourceVersion": "1000"`, `"resourceVersion": "2741"`,
	).Replace(string(input))
	if renamed == string(input) {
		t.Fatal("renaming changed nothing")
	}
	restarted := reverseItems(t, []byte(renamed))

	staged := func(t *testing.T, inputs ...[]byte) merge.Preview {
		t.Helper()
		g := graph.New(reg)
		pending := merge.NewPending(g, reg)
		var last merge.Staged
		for i, in := range inputs {
			s, err := pending.Stage(importInput(t, in), source)
			if err != nil {
				t.Fatalf("Stage: %v", err)
			}
			last = s
			if i < len(inputs)-1 {
				if err := pending.Confirm(s.ID); err != nil {
					t.Fatalf("Confirm: %v", err)
				}
			}
		}
		return last.Preview
	}

	t.Run("pods and ReplicaSets renamed", func(t *testing.T) {
		if p := staged(t, input, restarted); !p.Empty() {
			t.Errorf("re-import stages changes: %+v; want none", p)
		}
	})

	t.Run("same output again", func(t *testing.T) {
		if p := staged(t, input, input); !p.Empty() {
			t.Errorf("re-import stages changes: %+v; want none", p)
		}
	})

	t.Run("pod IP changed", func(t *testing.T) {
		moved := bytes.ReplaceAll(restarted, []byte("10.244.2.10"), []byte("10.244.2.11"))
		p := staged(t, input, moved)
		var changed []string
		for _, n := range p.Nodes {
			for _, v := range n.Values {
				changed = append(changed, n.Type+" "+v.Name)
			}
		}
		if want := []string{"k8s-workload pod-ips"}; !slices.Equal(changed, want) {
			t.Errorf("changes staged: %v; want %v", changed, want)
		}
	})
}

func reverseItems(t *testing.T, input []byte) []byte {
	t.Helper()
	var l map[string]any
	if err := json.Unmarshal(input, &l); err != nil {
		t.Fatal(err)
	}
	items, _ := l["items"].([]any)
	slices.Reverse(items)
	out, err := json.MarshalIndent(l, "", "    ")
	if err != nil {
		t.Fatal(err)
	}
	return out
}
