package domain

import (
	"sort"
	"strings"
	"time"
)

func FilterCases(cases []Case, options ListOptions, asOf time.Time) []Case {
	view := options.View
	if view == "" {
		view = ViewActive
	}
	filtered := make([]Case, 0, len(cases))
	for _, item := range cases {
		if options.Phase != "" && item.Phase != options.Phase ||
			options.BlockedOn != "" && item.BlockedOn != options.BlockedOn ||
			options.Site != "" && item.Site != options.Site ||
			options.Provider != "" && item.ContractingProvider != options.Provider ||
			options.Owner != "" && item.Owner != options.Owner {
			continue
		}
		overdue := item.Phase != PhaseClosed && item.NextActionDueAt != nil && item.NextActionDueAt.Before(asOf)
		switch view {
		case ViewActive:
			if item.Phase == PhaseClosed {
				continue
			}
		case ViewOverdue:
			if !overdue {
				continue
			}
		case ViewClosed:
			if item.Phase != PhaseClosed {
				continue
			}
		case ViewAll:
		default:
			continue
		}
		filtered = append(filtered, item)
	}
	sort.Slice(filtered, func(i, j int) bool {
		if filtered[i].CreatedAt.Equal(filtered[j].CreatedAt) {
			return filtered[i].ID < filtered[j].ID
		}
		return filtered[i].CreatedAt.Before(filtered[j].CreatedAt)
	})
	return filtered
}

func FindDuplicates(cases []Case) []DuplicateWarning {
	groups := make(map[string]map[string]struct{})
	values := make(map[string]ExternalRef)
	for _, item := range cases {
		if item.Phase == PhaseClosed {
			continue
		}
		for _, ref := range item.ExternalRefs {
			ref.System = strings.TrimSpace(ref.System)
			ref.Provider = strings.TrimSpace(ref.Provider)
			ref.TicketID = strings.TrimSpace(ref.TicketID)
			key := ticketKey(ref)
			if groups[key] == nil {
				groups[key] = make(map[string]struct{})
				values[key] = ref
			}
			groups[key][item.ID] = struct{}{}
		}
	}
	keys := make([]string, 0, len(groups))
	for key, ids := range groups {
		if len(ids) > 1 {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	warnings := make([]DuplicateWarning, 0, len(keys))
	for _, key := range keys {
		ids := make([]string, 0, len(groups[key]))
		for id := range groups[key] {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		ref := values[key]
		warnings = append(warnings, DuplicateWarning{
			System: ref.System, Provider: ref.Provider, TicketID: ref.TicketID, CaseIDs: ids,
		})
	}
	return warnings
}
