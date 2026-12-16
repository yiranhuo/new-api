package dto

type ChannelPinSource string

const (
	PinSourceToken      ChannelPinSource = "token"       // Rank 0, highest
	PinSourceOriginTask ChannelPinSource = "origin_task" // Rank 10
)

const (
	PinRankToken      = 0
	PinRankOriginTask = 10
)

type PinRetryMode int

const (
	PinRetrySameChannel PinRetryMode = iota
	PinRetrySingleAttempt
)

func (m PinRetryMode) Stricter(other PinRetryMode) PinRetryMode {
	if m == PinRetrySingleAttempt || other == PinRetrySingleAttempt {
		return PinRetrySingleAttempt
	}
	return PinRetrySameChannel
}

type ChannelPin struct {
	ChannelId int
	Source    ChannelPinSource
	Rank      int
	RetryMode PinRetryMode
}

type ChannelFilterKind string

const (
	FilterRequestPath        ChannelFilterKind = "request_path"
	FilterTaskPluginEndpoint ChannelFilterKind = "task_plugin_endpoint"
	FilterTaskPluginIdentity ChannelFilterKind = "task_plugin_identity"
	FilterResponsesWebSocket ChannelFilterKind = "responses_websocket"
	FilterUserChannelRoute   ChannelFilterKind = "user_channel_route"
)

type ChannelFilter struct {
	Kind                   ChannelFilterKind
	RequestPath            string
	TaskPluginKey          string
	TaskPluginKeys         []string
	TaskPluginChannelTypes []int
	// TaskPluginRelayOnly excludes endpoint candidates after an ordinary relay
	// channel wins selection, so retries keep using the same protocol handler.
	TaskPluginRelayOnly bool
	// UserId and AllowedChannelIDs narrow selection to channels assigned to a
	// user (and keep exclusive_users_only channels off limits to unassigned users).
	UserId            int
	AllowedChannelIDs []int
}

type ChannelConstraints struct {
	Pins    []ChannelPin
	Filters []ChannelFilter
}

func (cc *ChannelConstraints) AddPin(p ChannelPin) {
	if cc == nil {
		return
	}
	cc.Pins = append(cc.Pins, p)
}

func (cc *ChannelConstraints) AddFilter(f ChannelFilter) {
	if cc == nil {
		return
	}
	cc.Filters = append(cc.Filters, f)
}

func (cc *ChannelConstraints) HasFilterKind(kind ChannelFilterKind) bool {
	if cc == nil {
		return false
	}
	for _, f := range cc.Filters {
		if f.Kind == kind {
			return true
		}
	}
	return false
}

// HasUserChannelWhitelist reports whether the request carries a non-empty
// user-to-channel whitelist constraint.
func (cc *ChannelConstraints) HasUserChannelWhitelist() bool {
	if cc == nil {
		return false
	}
	for _, f := range cc.Filters {
		if f.Kind == FilterUserChannelRoute && len(f.AllowedChannelIDs) > 0 {
			return true
		}
	}
	return false
}

// FiltersWithUserChannelFallback returns a copy of Filters where any
// FilterUserChannelRoute whitelist is relaxed to the default pool while still
// honoring ExclusiveUsersOnly protection on other users' exclusive channels.
func (cc *ChannelConstraints) FiltersWithUserChannelFallback() []ChannelFilter {
	if cc == nil || len(cc.Filters) == 0 {
		return nil
	}
	out := make([]ChannelFilter, 0, len(cc.Filters))
	for _, f := range cc.Filters {
		if f.Kind == FilterUserChannelRoute {
			out = append(out, ChannelFilter{
				Kind:   FilterUserChannelRoute,
				UserId: f.UserId,
			})
			continue
		}
		out = append(out, f)
	}
	return out
}

// ResolvedPin returns the winning pin after priority resolution.
// Lowest Rank wins. Pins that name the same channel are merged (stricter RetryMode).
// overridden lists pins that lost to a different channel (for warn logging).
func (cc *ChannelConstraints) ResolvedPin() (ChannelPin, bool, []ChannelPin) {
	if cc == nil || len(cc.Pins) == 0 {
		return ChannelPin{}, false, nil
	}

	merged := make(map[int]ChannelPin, len(cc.Pins))
	order := make([]int, 0, len(cc.Pins))
	for _, pin := range cc.Pins {
		existing, seen := merged[pin.ChannelId]
		if !seen {
			merged[pin.ChannelId] = pin
			order = append(order, pin.ChannelId)
			continue
		}
		existing.RetryMode = existing.RetryMode.Stricter(pin.RetryMode)
		if pin.Rank < existing.Rank {
			existing.Rank = pin.Rank
			existing.Source = pin.Source
		}
		merged[pin.ChannelId] = existing
	}

	winner := merged[order[0]]
	for _, channelID := range order[1:] {
		candidate := merged[channelID]
		if candidate.Rank < winner.Rank {
			winner = candidate
		}
	}

	var overridden []ChannelPin
	for _, channelID := range order {
		candidate := merged[channelID]
		if candidate.ChannelId != winner.ChannelId {
			overridden = append(overridden, candidate)
		}
	}
	return winner, true, overridden
}

func (cc *ChannelConstraints) SuppressesRetry() bool {
	pin, found, _ := cc.ResolvedPin()
	return found && pin.RetryMode == PinRetrySingleAttempt
}
