package common

import "testing"

func TestMessageWithRequestIdKeepsOneLayer(t *testing.T) {
	cases := []struct {
		name    string
		message string
		id      string
		want    string
	}{
		{
			name:    "plain message",
			message: "invalid signature",
			id:      "req-1",
			want:    "invalid signature (request id: req-1)",
		},
		{
			name:    "upstream suffix is replaced, not stacked",
			message: "invalid signature (request id: upstream-1)",
			id:      "req-2",
			want:    "invalid signature (request id: req-2)",
		},
		{
			name:    "three nested upstream suffixes collapse to one",
			message: "invalid signature (request id: hop-1) (request id: hop-2) (request id: hop-3)",
			id:      "req-3",
			want:    "invalid signature (request id: req-3)",
		},
		{
			name:    "markers inside the message body survive",
			message: "invalid signature (request id: hop-1) for messages.1",
			id:      "req-4",
			want:    "invalid signature (request id: hop-1) for messages.1 (request id: req-4)",
		},
		{
			name:    "empty id only strips upstream suffixes",
			message: "invalid signature (request id: hop-1)",
			id:      "",
			want:    "invalid signature",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := MessageWithRequestId(tc.message, tc.id); got != tc.want {
				t.Fatalf("MessageWithRequestId(%q, %q) = %q, want %q", tc.message, tc.id, got, tc.want)
			}
		})
	}
}

func TestMessageWithRequestIdCanSuppressTheSuffix(t *testing.T) {
	previous := SuppressRequestIdSuffix
	SuppressRequestIdSuffix = true
	t.Cleanup(func() { SuppressRequestIdSuffix = previous })

	got := MessageWithRequestId("invalid signature (request id: upstream-1)", "req-5")
	if want := "invalid signature"; got != want {
		t.Fatalf("MessageWithRequestId() = %q, want %q", got, want)
	}
}

func TestMessageWithRequestIdDoesNotRepeatUpstreamIds(t *testing.T) {
	got := MessageWithRequestId("invalid signature (request id: upstream-1)", "req-6")
	if got != "invalid signature (request id: req-6)" {
		t.Fatalf("unexpected message with upstream id carried through: %q", got)
	}
}
