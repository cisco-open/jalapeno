// Copyright (c) 2022-2025 Cisco Systems, Inc. and its affiliates
// All rights reserved.
//
// Redistribution and use in source and binary forms, with or without
// modification, are permitted provided that the following conditions are
// met:
//
//     * Redistributions of source code must retain the above copyright
// notice, this list of conditions and the following disclaimer.
//
// The contents of this file are licensed under the Apache License, Version 2.0
// (the "License"); you may not use this file except in compliance with the
// License. You may obtain a copy of the License at
//
// http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS, WITHOUT
// WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied. See the
// License for the specific language governing permissions and limitations under
// the License.

package arangodb

import (
	"fmt"
	"reflect"
	"sort"
	"testing"
)

func pdoc(proto int, router, prefix string, plen int, r bool) map[string]interface{} {
	return map[string]interface{}{
		"_key":          fmt.Sprintf("%d_0_0_0_0_%s_%d_%s", proto, prefix, plen, router),
		"protocol_id":   float64(proto),
		"domain_id":     float64(0),
		"igp_router_id": router,
		"prefix":        prefix,
		"prefix_len":    float64(plen),
		"prefix_attr_tlvs": map[string]interface{}{
			"flags": map[string]interface{}{"r_flag": r},
		},
	}
}

func keysOf(m map[string]bool) []string {
	var k []string
	for key := range m {
		k = append(k, key)
	}
	sort.Strings(k)
	return k
}

func TestSelectPrefixDocs(t *testing.T) {
	tests := []struct {
		name string
		docs []map[string]interface{}
		want []string
	}{
		{
			name: "leaked copies beside the original",
			docs: []map[string]interface{}{
				pdoc(1, "r17", "10.0.0.17", 32, false),
				pdoc(2, "r15", "10.0.0.17", 32, true),
				pdoc(2, "r16", "10.0.0.17", 32, true),
			},
			want: []string{"1_0_0_0_0_10.0.0.17_32_r17"},
		},
		{
			name: "two L2-only originators of one subnet both stay",
			docs: []map[string]interface{}{
				pdoc(2, "r15", "10.1.1.0", 24, false),
				pdoc(2, "r16", "10.1.1.0", 24, false),
			},
			want: []string{"2_0_0_0_0_10.1.1.0_24_r15", "2_0_0_0_0_10.1.1.0_24_r16"},
		},
		{
			name: "one router at both levels keeps the lowest protocol_id",
			docs: []map[string]interface{}{
				pdoc(2, "r16", "fc00:0:16::1", 128, false),
				pdoc(1, "r16", "fc00:0:16::1", 128, false),
			},
			want: []string{"1_0_0_0_0_fc00:0:16::1_128_r16"},
		},
		{
			name: "leaked copy with no original is kept",
			docs: []map[string]interface{}{
				pdoc(2, "r15", "10.9.9.0", 24, true),
			},
			want: []string{"2_0_0_0_0_10.9.9.0_24_r15"},
		},
		{
			name: "L2 origination by one router with a leaked copy elsewhere",
			docs: []map[string]interface{}{
				pdoc(2, "r20", "10.2.0.0", 24, false),
				pdoc(2, "r15", "10.2.0.0", 24, true),
			},
			want: []string{"2_0_0_0_0_10.2.0.0_24_r20"},
		},
		{
			name: "same prefix in another domain is a separate group",
			docs: func() []map[string]interface{} {
				d := pdoc(2, "r15", "10.3.0.1", 32, true)
				d["domain_id"] = float64(7)
				return []map[string]interface{}{pdoc(1, "r3", "10.3.0.1", 32, false), d}
			}(),
			want: []string{"1_0_0_0_0_10.3.0.1_32_r3", "2_0_0_0_0_10.3.0.1_32_r15"},
		},
		{
			name: "non IS-IS documents are not deduplicated per router",
			docs: []map[string]interface{}{
				pdoc(3, "r1", "10.4.0.0", 24, false),
				func() map[string]interface{} {
					d := pdoc(3, "r1", "10.4.0.0", 24, false)
					d["_key"] = "3_other"
					return d
				}(),
			},
			want: []string{"3_0_0_0_0_10.4.0.0_24_r1", "3_other"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := keysOf(selectPrefixDocs(tt.docs))
			sort.Strings(tt.want)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}

// TestSelectPrefixDocsLabShapes builds a 22-node IS-IS lab's ls_prefix shapes and checks that the
// graph-relevant router-to-prefix attachments equal what the earlier delete-based dedupe produced,
// while every router that advertises a prefix keeps it.
func TestSelectPrefixDocsLabShapes(t *testing.T) {
	var docs []map[string]interface{}
	// Two L1/L2 routers, r15 and r16, leak 4 loopbacks of L1-only routers into L2.
	for _, r := range []string{"r17", "r18", "r19", "r20"} {
		p := "10.0.0." + r[1:]
		docs = append(docs, pdoc(1, r, p, 32, false), pdoc(2, "r15", p, 32, true), pdoc(2, "r16", p, 32, true))
	}
	// r15 and r16 originate their own loopbacks at both levels.
	for _, r := range []string{"r15", "r16"} {
		p := "10.0.0." + r[1:]
		docs = append(docs, pdoc(1, r, p, 32, false), pdoc(2, r, p, 32, false))
	}
	// Point-to-point subnets advertised by both ends at Level 2 only.
	for i := 0; i < 5; i++ {
		p := fmt.Sprintf("2001:db8:%d::", i)
		docs = append(docs, pdoc(2, "r1", p, 127, false), pdoc(2, "r2", p, 127, false))
	}

	attach := func(keys map[string]bool, skipP2P bool) map[string]bool {
		out := map[string]bool{}
		for _, d := range docs {
			if !keys[d["_key"].(string)] {
				continue
			}
			if l := d["prefix_len"].(float64); skipP2P && (l == 30 || l == 31 || l == 126 || l == 127) {
				continue
			}
			out[fmt.Sprintf("%v|%v|%v", d["igp_router_id"], d["prefix"], d["prefix_len"])] = true
		}
		return out
	}
	sel := selectPrefixDocs(docs)
	got := attach(sel, true)

	// Old rule: keep a document only if it has no R flag and is not Level 2 when originals exist.
	old := map[string]bool{}
	for _, d := range docs {
		if d["protocol_id"].(float64) == 1 {
			old[d["_key"].(string)] = true
		}
	}
	if want := attach(old, true); !reflect.DeepEqual(got, want) {
		t.Errorf("attachments differ from the earlier dedupe:\n got %v\nwant %v", got, want)
	}
	if len(got) != 6 {
		t.Errorf("got %d graph attachments, want 6", len(got))
	}
	// The point-to-point subnets used to disappear entirely. Both ends are kept now.
	if n := len(attach(sel, false)) - len(got); n != 10 {
		t.Errorf("got %d point-to-point attachments, want 10", n)
	}
}

func TestParsePrefixKey(t *testing.T) {
	p, l, d, ok := parsePrefixKey("2_0_2_0_0_fc00:0:31::_48_0000.0000.0016")
	if !ok || p != "fc00:0:31::" || l != 48 || d != 0 {
		t.Errorf("got %q %d %d %v", p, l, d, ok)
	}
	if _, _, _, ok := parsePrefixKey("not_a_key"); ok {
		t.Error("expected failure for a malformed key")
	}
}
