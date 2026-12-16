package otlp

import (
	"context"
	"fmt"
	"math"
	"reflect"
	"slices"
	"strings"
	"time"

	"go.opentelemetry.io/otel/attribute"
	otellog "go.opentelemetry.io/otel/log"
	sdklog "go.opentelemetry.io/otel/sdk/log"
	"go.opentelemetry.io/otel/trace"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/internal/value"
)

// writer is the base.Writer of a stream, emitting the record of the entry
// its recorder records just before: the stream serializes an entry and
// writes its line holding its lock, so that the entry recorded is the one
// of the line written, which is ignored.
type writer struct {
	provider *sdklog.LoggerProvider
	logger   otellog.Logger
	timeout  time.Duration
	record   otellog.Record    // of the entry being written
	span     trace.SpanContext // of the ids of the entry being written
}

// WriteLine emits the record of the entry, to be exported in the
// background, from a context holding the span context of the trace and
// span ids of the entry, if any, so that the record carries them as its
// own trace and span ids.
func (w *writer) WriteLine(
	time.Time,
	string,
) error {
	ctx := context.Background()
	if w.span.HasTraceID() || w.span.HasSpanID() {
		ctx = trace.ContextWithSpanContext(ctx, w.span)
	}
	w.logger.Emit(ctx, w.record)
	w.record = otellog.Record{}
	w.span = trace.SpanContext{}
	return nil
}

// Close exports the records not exported yet, within the timeout, then
// shuts the exporter down, returning the error of the export.
func (w *writer) Close() error {
	ctx, cancel := context.WithTimeout(context.Background(), w.timeout)
	defer cancel()
	return w.provider.Shutdown(ctx)
}

// recorder is the serializer of a stream, recording the record of each
// entry in the writer, along with the span context of the hexadecimal
// trace and span ids held by the context of the entry at the traceField
// and spanField fields, and returning no line. The stream never closes
// its serializer nor asks for its id: it takes those methods from the nil
// serializer it embeds, never called.
type recorder struct {
	flam.ILogSerializer
	w          *writer
	traceField string
	spanField  string
}

func (r recorder) Serialize(
	timestamp time.Time,
	level flam.LogLevel,
	message string,
	ctx flam.IBag,
) string {
	var record otellog.Record
	record.SetTimestamp(timestamp)
	record.SetSeverity(severities[level])
	record.SetSeverityText(strings.ToUpper(level.String()))
	record.SetBody(attribute.StringValue(message))
	for key, val := range ctx.All() {
		record.AddAttributes(attribute.KeyValue{Key: attribute.Key(key), Value: valueOf(val)})
	}
	r.w.record = record
	r.w.span = trace.NewSpanContext(trace.SpanContextConfig{
		TraceID: recorderTraceID(ctx, r.traceField),
		SpanID:  recorderSpanID(ctx, r.spanField),
	})
	return ""
}

// severities are the severities of the levels the streams keep.
var severities = map[flam.LogLevel]otellog.Severity{
	flam.LogFatal:   otellog.SeverityFatal,
	flam.LogError:   otellog.SeverityError,
	flam.LogWarning: otellog.SeverityWarn,
	flam.LogNotice:  otellog.SeverityInfo2,
	flam.LogInfo:    otellog.SeverityInfo,
	flam.LogDebug:   otellog.SeverityDebug,
}

// recorderTraceID returns the trace id of the hexadecimal string held by
// the context at the field, or the invalid zero id when the field is
// empty, or holds no valid id.
func recorderTraceID(
	ctx flam.IBag,
	field string,
) trace.TraceID {
	if field == "" {
		return trace.TraceID{}
	}
	hex, _ := ctx.Get(field).(string)
	id, _ := trace.TraceIDFromHex(hex)
	return id
}

// recorderSpanID returns the span id of the hexadecimal string held by
// the context at the field, or the invalid zero id when the field is
// empty, or holds no valid id.
func recorderSpanID(
	ctx flam.IBag,
	field string,
) trace.SpanID {
	if field == "" {
		return trace.SpanID{}
	}
	hex, _ := ctx.Get(field).(string)
	id, _ := trace.SpanIDFromHex(hex)
	return id
}

// valueOf returns the attribute value of a context value, as documented
// by the package. A nil error, Stringer or bag, such as a nil pointer
// given as an error, is an empty value, as nil, so that its methods are
// never called on a nil receiver, which may panic.
func valueOf(
	val any,
) attribute.Value {
	switch v := val.(type) {
	case nil:
		return attribute.Value{}
	case error, fmt.Stringer, flam.IBag:
		if value.IsNil(v) {
			return attribute.Value{}
		}
	}

	switch v := val.(type) {
	case string:
		return attribute.StringValue(v)
	case bool:
		return attribute.BoolValue(v)
	case []byte:
		return attribute.ByteSliceValue(v)
	case time.Time:
		return attribute.StringValue(v.Format(time.RFC3339Nano))
	case error:
		return attribute.StringValue(v.Error())
	case fmt.Stringer:
		return attribute.StringValue(v.String())
	case flam.IBag:
		var kvs []attribute.KeyValue
		for key, item := range v.All() {
			kvs = append(kvs, attribute.KeyValue{Key: attribute.Key(key), Value: valueOf(item)})
		}
		return attribute.MapValue(kvs...)
	}

	rv := reflect.ValueOf(val)
	switch rv.Kind() {
	case reflect.String:
		return attribute.StringValue(rv.String())
	case reflect.Bool:
		return attribute.BoolValue(rv.Bool())
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return attribute.Int64Value(rv.Int())
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		if n := rv.Uint(); n <= math.MaxInt64 {
			return attribute.Int64Value(int64(n))
		}
	case reflect.Float32, reflect.Float64:
		return attribute.Float64Value(rv.Float())
	case reflect.Slice, reflect.Array:
		values := make([]attribute.Value, rv.Len())
		for i := range values {
			values[i] = valueOf(rv.Index(i).Interface())
		}
		return attribute.SliceValue(values...)
	case reflect.Map:
		if rv.Type().Key().Kind() == reflect.String {
			keys := make([]string, 0, rv.Len())
			items := map[string]any{}
			for iter := rv.MapRange(); iter.Next(); {
				key := iter.Key().String()
				keys = append(keys, key)
				items[key] = iter.Value().Interface()
			}
			slices.Sort(keys)
			kvs := make([]attribute.KeyValue, len(keys))
			for i, key := range keys {
				kvs[i] = attribute.KeyValue{Key: attribute.Key(key), Value: valueOf(items[key])}
			}
			return attribute.MapValue(kvs...)
		}
	}
	return attribute.StringValue(fmt.Sprint(val))
}
