// One forward transition at UTC tick 2. Offset changes from zero to 1 or 2.
// Policies 0..3 are skip, shift forward, shift backward, next valid.
// Interval phase 3 disables the interval. Exclusions inspect resolved labels.
module Gap {
  pure val ticks = 0.to(4)
  pure val labels = 0.to(6)
  pure val end = 5
  pure def local(t:int,j:int):int = if (t<2) t else t+j

  // Reference: move each selected civil label to a valid civil label
  // first, then convert to UTC. A skipped label maps to the end sentinel.
  pure def resolve(w:int,j:int,m:int):int = {
    val valid = if (w<2 or w>=2+j) w
      else if (m==0) end+j
      else if (m==1) w+j
      else if (m==2) w-j
      else 2+j
    if (valid<2) valid else valid-j
  }
  pure def oracle(ws:Set[int],xs:Set[int],p:int,c:int,j:int,m:int):Set[int] = {
    val calendar = ws.map(w=>resolve(w,j,m))
    val intervals = ticks.filter(t=>t%3==p)
    calendar.union(intervals).filter(t=>t<end and t>c and not(xs.contains(local(t,j))))
  }

  // Implementation: seek in UTC. In each half-open shift window,
  // search the missing labels using the opposite period's offset.
  pure def adjusted(t:int,ws:Set[int],j:int,m:int):bool =
    if (m==1) 2<=t and t<2+j and ws.contains(t)
    else if (m==2) 2-j<=t and t<2 and ws.contains(t+j)
    else m==3 and t==2 and ws.exists(w=>2<=w and w<2+j)
  pure def seek(ws:Set[int],xs:Set[int],p:int,c:int,j:int,m:int):int = {
    val candidates = ticks.filter(t=>
      t>c and not(xs.contains(local(t,j))) and
      (ws.contains(local(t,j)) or adjusted(t,ws,j,m) or t%3==p))
    candidates.fold(end,(a,b)=>if (a<b) a else b)
  }

  var selected:Set[int]
  var excluded:Set[int]
  var phase:int
  var cursor:int
  var jump:int
  var policy:int
  // Depth zero checks every cursor, including between two reordered
  // results. In simulation, advancing past a tie consumes every source.
  action init = {
    nondet ws = labels.powerset().oneOf()
    nondet xs = labels.powerset().oneOf()
    nondet p = 0.to(3).oneOf()
    nondet c = (-1).to(4).oneOf()
    nondet j = 1.to(2).oneOf()
    nondet m = 0.to(3).oneOf()
    all {selected'=ws,excluded'=xs,phase'=p,cursor'=c,jump'=j,policy'=m}
  }
  val result = seek(selected,excluded,phase,cursor,jump,policy)
  val expected = oracle(selected,excluded,phase,cursor,jump,policy)
  val correct = and {
    result>cursor or cursor==end,
    if (result==end) expected==Set()
    else expected.contains(result) and expected.forall(t=>result<=t)
  }
  action step = all {
    selected'=selected,excluded'=excluded,phase'=phase,cursor'=result,
    jump'=jump,policy'=policy
  }

  run orderingTest = and {
    // Label 4 occurs at 2, before shifted label 3 at 3.
    seek(Set(3,4),Set(),3,-1,2,1)==2,
    seek(Set(3,4),Set(),3,2,2,1)==3,
    // Label 2 shifts back to tick 0, before literal 1.
    seek(Set(1,2),Set(),3,-1,2,2)==0,
    seek(Set(1,2),Set(),3,0,2,2)==1,
    // Two snapped labels, one literal and an interval all meet at 2.
    seek(Set(2,3,4),Set(),2,-1,2,3)==2,
    seek(Set(2,3,4),Set(),2,2,2,3)==end,
    seek(Set(2,3,4),Set(4),2,-1,2,3)==end,
    seek(Set(2,3),Set(2,3),3,-1,2,3)==2
  }
}
