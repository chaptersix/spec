// Portable arithmetic experiment. Inputs are whole seconds, after Temporal
// duration normalization. i64::MIN means invalid input or output overflow.
#[no_mangle]
pub extern "C" fn schedule_next(ts: i64, every: i64, phase: i64) -> i64 {
    if every <= 0 || phase < 0 || phase > every {
        return i64::MIN;
    }
    let rem = (phase - ts.rem_euclid(every)).rem_euclid(every);
    ts.checked_add(if rem == 0 { every } else { rem }).unwrap_or(i64::MIN)
}
