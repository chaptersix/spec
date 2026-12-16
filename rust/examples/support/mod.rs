#[cfg(feature = "measure-alloc")]
pub mod accounting {
    use std::alloc::{GlobalAlloc, Layout, System};
    use std::sync::atomic::{AtomicUsize, Ordering::Relaxed};
    pub static LIVE: AtomicUsize = AtomicUsize::new(0);
    pub static TOTAL: AtomicUsize = AtomicUsize::new(0);
    pub static COUNT: AtomicUsize = AtomicUsize::new(0);
    struct Meter;
    // SAFETY: forward the supplied layout and pointer unchanged to System.
    // Relaxed counters never allocate and are used only by this serial example.
    unsafe impl GlobalAlloc for Meter {
        unsafe fn alloc(&self, l: Layout) -> *mut u8 {
            let p = unsafe { System.alloc(l) };
            if !p.is_null() {
                LIVE.fetch_add(l.size(), Relaxed);
                TOTAL.fetch_add(l.size(), Relaxed);
                COUNT.fetch_add(1, Relaxed);
            }
            p
        }
        unsafe fn dealloc(&self, p: *mut u8, l: Layout) {
            LIVE.fetch_sub(l.size(), Relaxed);
            unsafe { System.dealloc(p, l) }
        }
        unsafe fn realloc(&self, p: *mut u8, l: Layout, n: usize) -> *mut u8 {
            let q = unsafe { System.realloc(p, l, n) };
            if !q.is_null() {
                LIVE.fetch_add(n, Relaxed);
                LIVE.fetch_sub(l.size(), Relaxed);
                TOTAL.fetch_add(n, Relaxed);
                COUNT.fetch_add(1, Relaxed);
            }
            q
        }
    }
    #[global_allocator]
    static ALLOC: Meter = Meter;
    pub fn read() -> (usize, usize, usize) {
        (TOTAL.load(Relaxed), COUNT.load(Relaxed), LIVE.load(Relaxed))
    }
}
#[cfg(not(feature = "measure-alloc"))]
pub mod accounting {
    pub fn read() -> (usize, usize, usize) {
        (0, 0, 0)
    }
}
