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

import (
	"testing"

	"github.com/sbezverk/gobmp/pkg/base"
	"github.com/sbezverk/gobmp/pkg/message"
)

func TestLSSRv6SIDMakeKey(t *testing.T) {
	mk := func(proto base.ProtoID, router string) *lsSRv6SIDArangoMessage {
		return &lsSRv6SIDArangoMessage{LSSRv6SID: &message.LSSRv6SID{
			ProtocolID: proto, IGPRouterID: router, SRv6SID: "fc00:0:15::",
		}}
	}
	tests := []struct {
		name string
		msg  *lsSRv6SIDArangoMessage
		want string
	}{
		{"level 1", mk(base.ISISL1, "0000.0000.0015"), "1_0_0000.0000.0015_fc00:0:15::"},
		{"level 2", mk(base.ISISL2, "0000.0000.0015"), "2_0_0000.0000.0015_fc00:0:15::"},
		{"anycast on other router", mk(base.ISISL2, "0000.0000.0016"), "2_0_0000.0000.0016_fc00:0:15::"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.msg.MakeKey(); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}
