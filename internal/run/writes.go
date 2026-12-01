// Calendar writes: diffPlan's WriteOps applied in delete/patch/insert phases
// with cross-healing fallbacks for List-then-write races. Calendar first,
// store second (ADR 0007).
package run

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/aries1980/lodo/internal/calendar"
	"github.com/aries1980/lodo/internal/fanout"
	"github.com/aries1980/lodo/internal/reconcile"
)

// writeWorkers bounds concurrent calendar writes within one operation phase.
// Four keeps Google's write quota comfortable and matches the read bound
// (ADR 0025).
const writeWorkers = 4

// ConditionalCalendar is the optional conditional-write surface: updates
// and deletes guarded by the observed event's ETag (If-Match).
type ConditionalCalendar interface {
	PatchIfMatch(ctx context.Context, id, etag string, e calendar.Event) (calendar.Event, error)
	DeleteIfMatch(ctx context.Context, id, etag string) error
}

// staleWriteError means the calendar changed between List/Get and the write
// (HTTP 412 Precondition Failed, 404/410 on patch, or a 409 insert collision
// with a live future Managed event). The caller must re-read and re-reconcile
// before writing again.
type staleWriteError struct {
	op      string
	eventID string
	adoptID string
	cause   error
}

func (e *staleWriteError) Error() string {
	return fmt.Sprintf("%s %s: calendar state changed concurrently (%v)", e.op, e.eventID, e.cause)
}

func (e *staleWriteError) Unwrap() error { return e.cause }

// applyWrites issues the calendar mutations in stable phases: deletes,
// patches, then inserts. Each phase runs independently with a bounded
// fan-out; later phases wait for earlier ones. The barrier matters: a
// corrupt Managed event with an unusable pointer is deleted, while the plan
// can insert a Block whose deterministic id is the same event id. Delete
// must finish before that insert, or the insert's 409 fallback patches the
// event the delete then removes.
//
// A delete 404 is already-gone success; a delete 412 means the event changed
// since List and requires re-reconciliation. A patch 404/410 or 412 also
// triggers re-reconciliation rather than blindly recreating a deleted event.
// An insert 409 inspects the existing event via Get: non-managed events are
// never overwritten, live future Managed events trigger re-reconciliation and
// adoption, and expired past events are conditionally patched into place.
func applyWrites(ctx context.Context, cal Calendar, writes []WriteOp) error {
	return applyWritesAt(ctx, cal, writes, time.UTC, time.Time{})
}

func applyWritesAt(ctx context.Context, cal Calendar, writes []WriteOp, loc *time.Location, now time.Time) error {
	for _, op := range []string{"delete", "patch", "insert"} {
		batch := writesOfOp(writes, op)
		if len(batch) == 0 {
			continue
		}
		_, err := fanout.Do(ctx, len(batch), writeWorkers, func(ctx context.Context, i int) (struct{}, error) {
			return struct{}{}, applyWrite(ctx, cal, batch[i], loc, now)
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// writesOfOp filters one phase, preserving the stable event-id order
// diffPlan produced.
func writesOfOp(writes []WriteOp, op string) []WriteOp {
	out := make([]WriteOp, 0, len(writes))
	for _, write := range writes {
		if write.Op == op {
			out = append(out, write)
		}
	}
	return out
}

// applyWrite dispatches one calendar mutation to its per-op helper so each
// path stays flat.
func applyWrite(ctx context.Context, cal Calendar, op WriteOp, loc *time.Location, now time.Time) error {
	switch op.Op {
	case "delete":
		return applyDelete(ctx, cal, op)
	case "patch":
		return applyPatch(ctx, cal, op)
	case "insert":
		return applyInsert(ctx, cal, op, loc, now)
	default:
		return fmt.Errorf("run: unknown write op %q", op.Op)
	}
}

func patchEventWithETag(ctx context.Context, cal Calendar, id, etag string, e calendar.Event) (calendar.Event, error) {
	if etag != "" {
		if cc, ok := cal.(ConditionalCalendar); ok {
			return cc.PatchIfMatch(ctx, id, etag, e)
		}
	}
	return cal.Patch(ctx, id, e)
}

func deleteEventWithETag(ctx context.Context, cal Calendar, id, etag string) error {
	if etag != "" {
		if cc, ok := cal.(ConditionalCalendar); ok {
			return cc.DeleteIfMatch(ctx, id, etag)
		}
	}
	return cal.Delete(ctx, id)
}

// applyDelete removes one Managed event. A missing event is already-gone
// success; a 412 ETag mismatch means the event changed concurrently.
func applyDelete(ctx context.Context, cal Calendar, op WriteOp) error {
	err := deleteEventWithETag(ctx, cal, op.EventID, op.ETag)
	if err == nil || isNotFound(err) {
		return nil
	}
	if isPreconditionFailed(err) {
		return &staleWriteError{op: "delete", eventID: op.EventID, cause: err}
	}
	return err
}

// applyInsert creates one Managed event. On 409 Already Exists, inspect the
// existing event via Get before deciding: refuse to overwrite non-managed
// events, re-reconcile on live future Managed events, and conditionally patch
// expired past events into place.
func applyInsert(ctx context.Context, cal Calendar, op WriteOp, loc *time.Location, now time.Time) error {
	if _, err := cal.Insert(ctx, insertPayload(op)); err == nil {
		return nil
	} else if !isAlreadyExists(err) {
		return err
	} else {
		cur, getErr := cal.Get(ctx, op.EventID)
		if getErr != nil {
			if isNotFound(getErr) {
				return &staleWriteError{op: "insert", eventID: op.EventID, cause: err}
			}
			return getErr
		}
		if !cur.Managed() {
			return fmt.Errorf("calendar event %s already exists without lodo=true ownership; refusing to overwrite", op.EventID)
		}
		if loc == nil {
			loc = time.UTC
		}
		if !now.IsZero() {
			if _, end, spanErr := cur.Span(loc); spanErr == nil && end.After(now) && !reconcile.OwnSpan(cur, op.Start, op.End) {
				return &staleWriteError{op: "insert", eventID: op.EventID, adoptID: op.EventID, cause: err}
			}
		}
		if _, patchErr := patchEventWithETag(ctx, cal, op.EventID, cur.ETag, patchPayload(op)); patchErr != nil {
			if isPreconditionFailed(patchErr) || isNotFound(patchErr) {
				return &staleWriteError{op: "insert", eventID: op.EventID, adoptID: op.EventID, cause: patchErr}
			}
			return patchErr
		}
		return nil
	}
}

// applyPatch moves or updates one Managed event conditionally via its observed
// ETag. A 412 ETag mismatch or 404/410 (user deleted concurrently) triggers
// re-reconciliation rather than overwriting or recreating the event.
func applyPatch(ctx context.Context, cal Calendar, op WriteOp) error {
	if _, err := patchEventWithETag(ctx, cal, op.EventID, op.ETag, patchPayload(op)); err == nil {
		return nil
	} else if isPreconditionFailed(err) || isNotFound(err) {
		return &staleWriteError{op: "patch", eventID: op.EventID, cause: err}
	} else {
		return err
	}
}

func insertPayload(op WriteOp) calendar.Event {
	event := eventTimes(op)
	event.ID = op.EventID
	event.ExtendedProperties = calendar.Extended{Private: privateProps(op)}
	event.Reminders = &calendar.Reminders{UseDefault: true}
	return event
}

func patchPayload(op WriteOp) calendar.Event {
	event := eventTimes(op)
	event.ExtendedProperties = calendar.Extended{Private: privateProps(op)}
	return event
}

// privateProps is the Managed-event ownership record plus the span marker
// reconciliation uses to recognise Lodo's own delayed write. Patches send
// the whole map: Google's PATCH replaces the private bag, so omitting the
// ownership keys would orphan the event.
func privateProps(op WriteOp) map[string]string {
	priv := map[string]string{
		"lodo": "true", "task": op.TaskID, "block": strconv.Itoa(op.BlockIndex),
		"lodo-span": reconcile.SpanMarker(op.Start, op.End),
	}
	if op.Graph != "" {
		priv["graph"] = op.Graph
	}
	return priv
}

func eventTimes(op WriteOp) calendar.Event {
	tz := ""
	if !op.Start.IsZero() {
		if loc := op.Start.Location(); loc != nil {
			tz = loc.String()
		}
	}
	return calendar.Event{
		Summary: op.Summary,
		Start:   calendar.EventTime{DateTime: op.Start.Format(time.RFC3339), TimeZone: tz},
		End:     calendar.EventTime{DateTime: op.End.Format(time.RFC3339), TimeZone: tz},
	}
}

func isNotFound(err error) bool {
	if err == nil {
		return false
	}
	if code, ok := calendar.StatusCodeOf(err); ok {
		// 410 is Google's "gone" for an event that was deleted.
		// A status is authoritative: any other code (500, 403, …) is
		// an API failure, never a deletion, even if its message
		// happens to mention 404.
		return code == http.StatusNotFound || code == http.StatusGone
	}
	// No status (network wrap, test double without APIError): match only
	// structured not-found signals, never a bare "404" substring which
	// misfires on e.g. "error 4040" or an unrelated id.
	s := strings.ToLower(err.Error())
	return strings.Contains(s, "no such event") ||
		strings.Contains(s, "notfound") ||
		strings.Contains(s, "resource has been deleted") ||
		strings.Contains(s, "http 404") || strings.Contains(s, "http 410") ||
		strings.Contains(s, `"code":404`) || strings.Contains(s, `"code":410`)
}

// isAlreadyExists reports Google's duplicate-id failure on insert: HTTP 409
// ("The requested identifier already exists"). The deterministic event id
// collides whenever the event lives on the calendar but outside the list
// window, so the caller patches the existing event into place instead.
func isAlreadyExists(err error) bool {
	if err == nil {
		return false
	}
	if code, ok := calendar.StatusCodeOf(err); ok {
		// Authoritative: a non-409 API failure is never an id collision,
		// even if its body mentions duplicates.
		return code == http.StatusConflict
	}
	s := strings.ToLower(err.Error())
	return strings.Contains(s, "already exists") || strings.Contains(s, "duplicate")
}

// isPreconditionFailed reports Google's ETag mismatch failure: HTTP 412.
func isPreconditionFailed(err error) bool {
	if err == nil {
		return false
	}
	if code, ok := calendar.StatusCodeOf(err); ok {
		// Authoritative: a non-412 API failure is never an ETag mismatch.
		return code == http.StatusPreconditionFailed
	}
	s := strings.ToLower(err.Error())
	return strings.Contains(s, "precondition failed") || strings.Contains(s, "http 412")
}
