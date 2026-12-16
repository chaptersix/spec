// Chronology, exclusion and FarmHash come from the same Rust engine as
// the reference. This layer owns the transactional batch and cursor policy.
const Event = extern struct { nominal: i64, actual: i64, warning: u8 };
extern fn seek_event(ctx: *anyopaque, after: i64, out: *Event) i32;

export fn zig_page(ctx: *anyopaque, cursor: *i64, bound: i64, preview: bool, jitter: i64, out: [*]Event, count: usize) i32 {
    var after = if (preview) @max(cursor.*, bound -| jitter) else cursor.*;
    var n: usize = 0;
    while (n < count) {
        var event: Event = undefined;
        const status = seek_event(ctx, after, &event);
        if (status < 0) return -1;
        if (status == 0 or (!preview and event.actual > bound)) break;
        after = event.nominal;
        if (preview and event.actual <= bound) continue;
        out[n] = event;
        n += 1;
    }
    if (!preview and n > 0) cursor.* = out[n - 1].actual;
    return @intCast(n);
}

export fn zig_update(revision: *usize, cursor: *i64, next: usize, effective: i64) void {
    if (revision.* != next) {
        revision.* = next;
        cursor.* = @max(cursor.*, effective);
    }
}
