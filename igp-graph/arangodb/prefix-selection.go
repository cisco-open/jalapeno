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
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"

	driver "github.com/arangodb/go-driver"
	"github.com/golang/glog"
)

// Raw ls_prefix documents are kept exactly as GoBMP wrote them. When a prefix is advertised more than
// once, the choice of which advertisement the graphs use is made here, at graph-build time.
//
// For one prefix, prefix_len, domain_id and MT ID:
//   - A document with the IS-IS R flag set (prefix_attr_tlvs.flags.r_flag) is a copy leaked from the
//     other level. It is skipped when at least one document without the R flag exists. If every
//     document has the flag set, they are all kept so the prefix is not lost.
//   - An IS-IS router that advertises the prefix at both levels has one document per level. The
//     document with the lowest protocol_id is kept.
//   - Documents from different routers are always kept. Two routers can originate the same prefix,
//     for example a shared subnet or an anycast prefix.
//
// protocol_id alone is never used to drop a document: a Level 2 document without the R flag is a
// genuine origination.

// isISISProtocol reports whether the protocol_id is IS-IS Level 1 or Level 2.
func isISISProtocol(protocolID float64) bool {
	return protocolID == 1 || protocolID == 2
}

// prefixMTID returns the MT ID of a raw ls_prefix document, 0 when absent. mt_id_tlv is an object
// in ls_prefix documents but an array in some other BGP-LS messages, so both are accepted.
func prefixMTID(doc map[string]interface{}) int {
	switch mt := doc["mt_id_tlv"].(type) {
	case map[string]interface{}:
		if id, ok := mt["mt_id"].(float64); ok {
			return int(id)
		}
	case []interface{}:
		for _, e := range mt {
			if m, ok := e.(map[string]interface{}); ok {
				if id, ok := m["mt_id"].(float64); ok {
					return int(id)
				}
			}
		}
	}
	return 0
}

// prefixRFlag reports whether the prefix attribute R flag is set on a raw ls_prefix document.
func prefixRFlag(doc map[string]interface{}) bool {
	attrs, _ := doc["prefix_attr_tlvs"].(map[string]interface{})
	flags, _ := attrs["flags"].(map[string]interface{})
	r, _ := flags["r_flag"].(bool)
	return r
}

type prefixGroupID struct {
	prefix    string
	prefixLen float64
	domainID  string
	mtid      int
}

func prefixGroupOf(doc map[string]interface{}) prefixGroupID {
	prefix, _ := doc["prefix"].(string)
	prefixLen, _ := doc["prefix_len"].(float64)
	return prefixGroupID{
		prefix:    prefix,
		prefixLen: prefixLen,
		domainID:  fmt.Sprint(doc["domain_id"]),
		mtid:      prefixMTID(doc),
	}
}

// selectPrefixDocs returns the _keys of the raw ls_prefix documents the graphs should be built from.
// docs may hold any number of prefixes. It does no I/O.
func selectPrefixDocs(docs []map[string]interface{}) map[string]bool {
	groups := make(map[prefixGroupID][]map[string]interface{})
	for _, d := range docs {
		g := prefixGroupOf(d)
		groups[g] = append(groups[g], d)
	}

	selected := make(map[string]bool, len(docs))
	for _, group := range groups {
		hasOriginal := false
		for _, d := range group {
			if !prefixRFlag(d) {
				hasOriginal = true
				break
			}
		}

		// Documents that survive the leak filter, with the best (lowest protocol_id) IS-IS
		// document per router.
		best := make(map[string]map[string]interface{})
		for _, d := range group {
			key, _ := d["_key"].(string)
			if key == "" || (hasOriginal && prefixRFlag(d)) {
				continue
			}
			proto, _ := d["protocol_id"].(float64)
			router, _ := d["igp_router_id"].(string)
			if !isISISProtocol(proto) || router == "" {
				selected[key] = true
				continue
			}
			if cur, ok := best[router]; !ok || prefixDocLess(d, cur) {
				best[router] = d
			}
		}
		for _, d := range best {
			selected[d["_key"].(string)] = true
		}
	}
	return selected
}

// prefixDocLess orders documents of one router by protocol_id, then _key, so the choice is stable.
func prefixDocLess(a, b map[string]interface{}) bool {
	pa, _ := a["protocol_id"].(float64)
	pb, _ := b["protocol_id"].(float64)
	if pa != pb {
		return pa < pb
	}
	return a["_key"].(string) < b["_key"].(string)
}

// prefixIsIPv6 reports whether a raw ls_prefix document belongs to the IPv6 topology (MT ID 2).
func prefixIsIPv6(doc map[string]interface{}) bool {
	switch mt := doc["mt_id_tlv"].(type) {
	case map[string]interface{}:
		id, _ := mt["mt_id"].(float64)
		return id == 2
	case []interface{}:
		for _, e := range mt {
			if m, ok := e.(map[string]interface{}); ok {
				if id, ok := m["mt_id"].(float64); ok && id == 2 {
					return true
				}
			}
		}
	}
	return false
}

// loadPrefixGroup reads every raw ls_prefix document for one prefix, prefix_len and domain_id.
func (a *arangoDB) loadPrefixGroup(ctx context.Context, prefix string, prefixLen, domainID interface{}) ([]map[string]interface{}, error) {
	query := fmt.Sprintf(`
		FOR p IN %s
		FILTER p.prefix == @prefix
		FILTER p.prefix_len == @prefixLen
		FILTER p.domain_id == @domainId
		RETURN p`, a.config.LSPrefix)
	cursor, err := a.db.Query(ctx, query, map[string]interface{}{
		"prefix":    prefix,
		"prefixLen": prefixLen,
		"domainId":  domainID,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to query ls_prefix documents for %s: %w", prefix, err)
	}
	defer cursor.Close()

	var docs []map[string]interface{}
	for {
		var d map[string]interface{}
		if _, err := cursor.ReadDocument(ctx, &d); err != nil {
			if driver.IsNoMoreDocuments(err) {
				return docs, nil
			}
			return nil, fmt.Errorf("error reading ls_prefix document: %w", err)
		}
		docs = append(docs, d)
	}
}

// reconcilePrefixGroup rebuilds the graph entries of every advertisement of one prefix after a change.
// Documents that are no longer selected lose their graph entries, selected ones are (re)created.
// excludeKey names a document that was just deleted and may still be readable.
func (a *arangoDB) reconcilePrefixGroup(ctx context.Context, prefix string, prefixLen, domainID interface{}, excludeKey string) error {
	all, err := a.loadPrefixGroup(ctx, prefix, prefixLen, domainID)
	if err != nil {
		return err
	}
	docs := all[:0]
	for _, d := range all {
		if k, _ := d["_key"].(string); k != excludeKey {
			docs = append(docs, d)
		}
	}
	selected := selectPrefixDocs(docs)

	sort.Slice(docs, func(i, j int) bool { return docs[i]["_key"].(string) < docs[j]["_key"].(string) })
	// Remove first, so a node's metadata never holds two entries for the same prefix.
	for _, d := range docs {
		if !selected[d["_key"].(string)] {
			if err := a.removePrefixFromGraph(ctx, d); err != nil {
				glog.Warningf("Failed to remove unselected prefix %v from graph: %v", d["_key"], err)
			}
		}
	}
	for _, d := range docs {
		if selected[d["_key"].(string)] {
			if err := a.processInitialPrefix(ctx, d); err != nil {
				glog.Warningf("Failed to process prefix %v: %v", d["_key"], err)
			}
		}
	}
	return nil
}

// removePrefixFromGraph removes what processInitialPrefix would have created for a prefix document:
// node metadata for host routes, vertex edges for other prefixes, nothing for point-to-point prefixes.
func (a *arangoDB) removePrefixFromGraph(ctx context.Context, prefix map[string]interface{}) error {
	prefixLen, ok := prefix["prefix_len"].(float64)
	if !ok {
		return fmt.Errorf("invalid prefix_len in prefix %v", prefix["_key"])
	}
	l := int32(prefixLen)
	if prefixIsIPv6(prefix) {
		switch {
		case l == 128:
			return a.removePrefixFromNodeMetadata(ctx, prefix)
		case l != 126 && l != 127:
			return a.removePrefixVertex(ctx, prefix, true)
		}
	} else {
		switch {
		case l == 32:
			return a.removePrefixFromNodeMetadata(ctx, prefix)
		case l != 30 && l != 31:
			return a.removePrefixVertex(ctx, prefix, false)
		}
	}
	return nil
}

// parsePrefixKey extracts prefix, prefix_len and domain_id from an ls_prefix _key of the form
// protocol_domain_mtid_area_ospfRouteType_prefix_prefixLen_router. It is used when a deleted
// document can no longer be read.
func parsePrefixKey(key string) (prefix string, prefixLen, domainID int, ok bool) {
	parts := strings.Split(key, "_")
	if len(parts) != 8 {
		return "", 0, 0, false
	}
	domainID, err1 := strconv.Atoi(parts[1])
	prefixLen, err2 := strconv.Atoi(parts[6])
	if err1 != nil || err2 != nil {
		return "", 0, 0, false
	}
	return parts[5], prefixLen, domainID, true
}
