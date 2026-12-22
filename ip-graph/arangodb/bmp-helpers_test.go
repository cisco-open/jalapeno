// Copyright (c) 2022 Cisco Systems, Inc. and its affiliates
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

import "testing"

func TestMakeLSSRv6SIDKey(t *testing.T) {
	base := map[string]interface{}{
		"protocol_id":   float64(2),
		"domain_id":     float64(0),
		"igp_router_id": "0000.0000.0015",
		"srv6_sid":      "fc00:0:15::",
	}
	with := func(k string, v interface{}) map[string]interface{} {
		m := map[string]interface{}{}
		for kk, vv := range base {
			m[kk] = vv
		}
		m[k] = v
		return m
	}
	tests := []struct {
		name string
		in   map[string]interface{}
		want string
	}{
		{"level 2", base, "2_0_0000.0000.0015_fc00:0:15::"},
		{"level 1", with("protocol_id", float64(1)), "1_0_0000.0000.0015_fc00:0:15::"},
		{"same SID on another router (anycast)", with("igp_router_id", "0000.0000.0016"), "2_0_0000.0000.0016_fc00:0:15::"},
		{"mt id is not part of the key", with("mt_id_tlv", map[string]interface{}{"mt_id": float64(2)}), "2_0_0000.0000.0015_fc00:0:15::"},
		{"missing protocol", func() map[string]interface{} { m := with("x", 1); delete(m, "protocol_id"); return m }(), ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := makeLSSRv6SIDKey(tt.in); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}
