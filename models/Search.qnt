// Small calendar refinement. Three four-hour days, a forward jump crossing
// midnight at UTC 3 and a rollback at UTC 8. Every modeled instant is a tick.
// Calendar days and hours are conjunctive, a UTC interval is additive, and
// excluded wall hours apply to both sources including both sides of a fold.
module Search {
  pure val end = 12
  pure val days = 0.to(2)
  pure val hours = 0.to(3)
  pure def earlier(a:int,b:int):int = if (a < b) a else b

  // Reference: evaluate every UTC tick directly. Phase 3 disables intervals.
  pure def wall(t:int, jump:int):int = if (t >= 3 and t < 8) t+jump else t
  pure def oracle(ds:Set[int],hs:Set[int],xs:Set[int],p:int,c:int,jump:int):Set[int] =
    0.to(11).filter(t => {
      val w = wall(t,jump)
      t > c and not(xs.contains(w % 4)) and
        ((ds.contains(w / 4) and hs.contains(w % 4)) or t % 3 == p)
    })

  // Search constant-offset segments in local coordinates. Pre-subtract
  // excluded hours and seek the first available slot within each eligible
  // day. Segment stops are exclusive, including at the transition itself.
  pure def segment(ds:Set[int],allowed:Set[int],c:int,lo:int,hi:int,off:int):int = {
    val floor = (if (c < lo) lo else c+1) + off
    val stop = hi+off
    ds.fold(end, (best,d) => {
      val base = 4*d
      val h = allowed.filter(x => x >= floor-base and x < stop-base)
        .fold(4,(a,b) => earlier(a,b))
      if (h==4) best else earlier(best,base+h-off)
    })
  }
  pure def seek(ds:Set[int],hs:Set[int],xs:Set[int],p:int,c:int,jump:int):int = {
    val allowed = hs.exclude(xs)
    val before = segment(ds,allowed,c,0,3,0)
    val shifted = segment(ds,allowed,c,3,8,jump)
    val after = segment(ds,allowed,c,8,end,0)
    // Build the UTC lattice independently of the local day. Exclusions
    // must still use local time even when a calendar and interval coincide.
    val interval = if (p==3) end else 0.to(3).fold(end,(best,k) => {
      val t = 3*k+p
      val off = if (t<3 or t>=8) 0 else jump
      if (t<=c or xs.contains((t+off)%4)) best else earlier(best,t)
    })
    earlier(interval,earlier(before,earlier(shifted,after)))
  }

  var dates:Set[int]
  var clock:Set[int]
  var skip:Set[int]
  var phase:int
  var cursor:int
  var shift:int
  // A complete single query is evaluated in the initial state. At depth
  // zero the checker quantifies over all 8*16*16*4*13*3 inputs. Simulation
  // also advances the cursor through exhaustion and tests the sentinel.
  action init = {
    nondet ds = days.powerset().oneOf()
    nondet hs = hours.powerset().oneOf()
    nondet xs = hours.powerset().oneOf()
    nondet p = 0.to(3).oneOf()
    nondet c = (-1).to(11).oneOf()
    nondet j = 0.to(2).oneOf()
    all { dates'=ds, clock'=hs, skip'=xs, phase'=p, cursor'=c, shift'=j }
  }
  val result = seek(dates,clock,skip,phase,cursor,shift)
  val matches = oracle(dates,clock,skip,phase,cursor,shift)
  val correct = and {
    result>cursor or cursor==end,
    if (result==end) matches==Set()
      else matches.contains(result) and matches.forall(t => result<=t)
  }
  action step = all {
    dates'=dates, clock'=clock, skip'=skip, phase'=phase, shift'=shift,
    cursor'=result
  }

  run boundariesTest = and {
    seek(days,Set(3),Set(),3,2,2)==5,
    seek(Set(1),Set(0),Set(),3,2,2)==end,
    seek(Set(2),Set(0),Set(),3,5,2)==6,
    seek(Set(2),Set(0),Set(),3,6,2)==8,
    seek(Set(2),Set(0),Set(0),0,5,2)==9,
    seek(Set(),Set(),Set(),2,8,2)==11,
    seek(days,hours,hours,0,-1,2)==end
  }
}
