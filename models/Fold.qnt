// One civil label, twelve UTC ticks, a gap at tick 3 and a fold at tick 8.
// Modes 0..3 mean both, earlier, later, skip. Resolve before filtering by
// cursor. Absolute interval events are unaffected by the calendar policy.
module Fold {
  pure val ticks = 0.to(11)
  pure def local(t:int, j:int):int = if (t>=3 and t<8) t+j else t
  pure def selected(ts:Set[int], mode:int):Set[int] =
    if (mode==0 or ts.size()<=1) ts
    else if (mode==1) ts.filter(t=>ts.forall(u=>t<=u))
    else if (mode==2) ts.filter(t=>ts.forall(u=>t>=u))
    else Set()
  // Candidate offsets (0 and j), checked against the actual zone.
  pure def resolve(w:int,j:int):Set[int] =
    Set(w,w-j).filter(t=>ticks.contains(t) and local(t,j)==w)
  // Independent reference: each repeated label occupies a known pair of
  // half-open intervals. Neither copy depends on the customer's cursor.
  pure def eligible(t:int,j:int,m:int):bool =
    if (t>=8-j and t<8) m==0 or m==1
    else if (t>=8 and t<8+j) m==0 or m==2
    else true
  var label:int
  var jump:int
  var policy:int
  var cursor:int
  var phase:int
  action init = {
    nondet w = ticks.oneOf()
    nondet j = 0.to(2).oneOf()
    nondet m = 0.to(3).oneOf()
    nondet c = (-1).to(11).oneOf()
    nondet p = 0.to(3).oneOf()
    all {label'=w,jump'=j,policy'=m,cursor'=c,phase'=p}
  }
  val calendar = selected(resolve(label,jump),policy)
  val matches = calendar.union(ticks.filter(t=>t%3==phase)).filter(t=>t>cursor)
  val correct = matches == ticks.filter(t=> t>cursor and
    (t%3==phase or (local(t,jump)==label and eligible(t,jump,policy))))
  action step = init
  run betweenTest = and {
    selected(resolve(8,2),1).filter(t=>t>6)==Set(),
    selected(resolve(8,2),2).filter(t=>t>6)==Set(8),
    selected(resolve(8,2),0)==Set(6,8),
    selected(resolve(8,2),3)==Set(),
    resolve(4,2)==Set()
  }
}
