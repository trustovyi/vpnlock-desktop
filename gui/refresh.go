package main

import (
	"context"
	"net"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/yourname/vpnlock/gui/license"
)

// Interface ordering and temporary link-local addresses are not network changes.
func networkID() string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return ""
	}
	var ids []string
	for _, i := range ifaces {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagLoopback != 0 {
			continue
		}
		addresses, err := i.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addresses {
			ip, _, err := net.ParseCIDR(a.String())
			if err == nil && ip.IsGlobalUnicast() {
				ids = append(ids, i.Name+"="+a.String())
			}
		}
	}
	sort.Strings(ids)
	return strings.Join(ids, ";")
}

type networkWatch struct {
	last, candidate string
	checked         time.Time
}

func (w *networkWatch) due(id string, now time.Time) bool {
	// Require two consecutive samples after a transition. Coalesce DHCP/TUN churn.
	if id == "" {
		w.last = ""
	}
	if id != w.candidate {
		w.candidate = id
		return false
	}
	elapsed := now.Sub(w.checked)
	if id == "" || elapsed < time.Minute || (id == w.last && elapsed < 5*time.Minute) {
		return false
	}
	w.checked = now
	w.last = id
	return true
}

func changedDNS(ctx context.Context, entries []EntryStatus, hosts []string, lookup func(context.Context, string) ([]string, error)) bool {
	for _, entry := range entries {
		if !slices.Contains(hosts, entry.Host) || !validHost(entry.Host) || net.ParseIP(entry.Host) != nil {
			continue
		}
		ips, err := lookup(ctx, entry.Host)
		if err == nil && len(ips) > 0 && !sameMembers(ips, entry.IPs) {
			return true
		}
	}
	return false
}

// Never toggle protection, overwrite a CLI subscription or silently change a user's LAN/direct policy.
func refreshArgs(view license.View, st Status, dnsChanged bool) []string {
	if len(st.Direct) > 0 && view.GeoVersion == "" {
		return nil
	}
	if !st.Active || !st.Enabled || st.SubHost != "" || view.Account.Status != license.Active || len(view.Settings.Allow) == 0 {
		return nil
	}
	cfg, err := settings(view)
	geoChanged := len(st.Direct) > 0 && view.GeoVersion != "" && view.GeoVersion != st.GeoVersion
	if err != nil || len(cfg.servers) == 0 || (!geoChanged && !dnsChanged && sameMembers(cfg.servers, st.Servers)) {
		return nil
	}
	return []string{"set", "--server", strings.Join(cfg.servers, ",")}
}

// Older firewall installations may lack the recovery address. Add it before attempting status.
func bootstrapArgs(view license.View, st Status) []string {
	if len(st.Direct) > 0 && view.GeoVersion == "" {
		return nil
	}
	if !st.Active || !st.Enabled || st.SubHost != "" || len(view.EndpointIPs) == 0 {
		return nil
	}
	servers := slices.Clone(st.Servers)
	for _, ip := range view.EndpointIPs {
		if !slices.Contains(servers, ip) {
			servers = append(servers, ip)
		}
	}
	if len(servers) == len(st.Servers) {
		return nil
	}
	return []string{"set", "--server", strings.Join(servers, ",")}
}
