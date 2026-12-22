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
	"strconv"

	"github.com/sbezverk/gobmp/pkg/message"
)

type lsSRv6SIDArangoMessage struct {
	*message.LSSRv6SID
}

func (s *lsSRv6SIDArangoMessage) MakeKey() string {
	// The key starts with the protocol ID, like the other ls_* collections. A router running
	// IS-IS in both levels advertises the same SID at each level (protocol IDs 1 and 2); without
	// the protocol ID the later message would overwrite the earlier one. The router ID stays in
	// the key, so the same SID value advertised by two routers (anycast) keeps one document per router.
	return strconv.Itoa(int(s.ProtocolID)) + "_" + strconv.Itoa(int(s.DomainID)) + "_" + s.IGPRouterID + "_" + s.SRv6SID
}
