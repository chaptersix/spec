// The caller provides seven valid row offsets. The vector path pads each
// row to a multiple of four words. Select the earliest matching rule.
const V = @Vector(4, u64);

export fn zig_scalar(words: [*]const u64, n: usize, offsets: *const [7]usize) usize {
    for (0..n) |i| {
        var bits = words[offsets[0] + i];
        inline for (1..7) |j| bits &= words[offsets[j] + i];
        if (bits != 0) return i * 64 + @ctz(bits);
    }
    return n * 64;
}

fn load(p: [*]const u64) V {
    return p[0..4].*;
}

export fn zig_vector(words: [*]const u64, n: usize, offsets: *const [7]usize) usize {
    var i: usize = 0;
    while (i < n) : (i += 4) {
        var bits = load(words + offsets[0] + i);
        inline for (1..7) |j| bits &= load(words + offsets[j] + i);
        if (@reduce(.Or, bits) != 0) {
            inline for (0..4) |k| {
                if (bits[k] != 0) return (i + k) * 64 + @ctz(bits[k]);
            }
        }
    }
    return n * 64;
}
