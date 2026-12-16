// A constant civil stride across one gap and one fold, in ten UTC ticks.
// At tick 3 the offset increases by j, at tick 6 it returns to zero.
// DTSTART is a valid civil label before the jump. EXDATE contains resolved
// instants. The cursor is exclusive and COUNT includes DTSTART.
module CountSeek {
  pure val ticks = 0.to(9)
  pure def local(t:int,j:int):int = if (t>=3 and t<6) t+j else t

  // Literal oracle: enumerate UTC copies and keep the first for each
  // selected civil label. Missing labels have no copy and consume no slot.
  pure def oracle(a:int,d:int,j:int,n:int,c:int,x:Set[int]):Set[int] = {
    val events = ticks.filter(t => {
      val w = local(t,j)
      w>=a and (w-a)%d==0 and ticks.forall(u => u>=t or local(u,j)!=w)
    })
    events.filter(t => events.filter(u => u<t).size()<n and t>c and not(x.contains(t)))
  }

  // Rank selection: count lattice points strictly before the gap, then
  // subtract that prefix from the number before its end. Jump directly
  // to the k-th valid civil label without visiting the preceding ones.
  pure def byRank(a:int,d:int,j:int,k:int):int = {
    val before = (3-a+d-1)/d
    val skipped = (3+j-a+d-1)/d - before
    val w = a+d*(if (k<before) k else k+skipped)
    // The shifted segment ends at civil label 6+j. Labels [6,6+j)
    // belong to the first copy even if the cursor has passed that copy.
    if (w>=3+j and w<6+j) w-j else w
  }
  pure def page(a:int,d:int,j:int,n:int,c:int,x:Set[int]):Set[int] =
    ticks.filter(k => k<n).map(k => byRank(a,d,j,k))
      .filter(t => t<10 and t>c and not(x.contains(t)))

  var anchor:int
  var stride:int
  var jump:int
  var limit:int
  var cursor:int
  var excluded:Set[int]

  // All 3*3*3*10*11*1024 inputs occur at depth zero. Comparing entire
  // remaining pages also checks exhaustion and every first successor.
  action init = {
    nondet a = 0.to(2).oneOf()
    nondet d = 1.to(3).oneOf()
    nondet j = 0.to(2).oneOf()
    nondet n = 1.to(10).oneOf()
    nondet c = (-1).to(9).oneOf()
    nondet x = ticks.powerset().oneOf()
    all {anchor'=a,stride'=d,jump'=j,limit'=n,cursor'=c,excluded'=x}
  }
  action step = init
  val correct = page(anchor,stride,jump,limit,cursor,excluded) ==
    oracle(anchor,stride,jump,limit,cursor,excluded)

  run boundaryTest = and {
    // Stride two starting at label 1 loses label 3, then reaches 5,7,9.
    page(1,2,2,4,-1,Set())==Set(1,3,5,9),
    // EXDATE removes the second event without extending COUNT.
    page(1,2,2,3,1,Set(3))==Set(5),
    // A seek between copies of 7 must not revive that occurrence.
    page(1,2,2,3,5,Set())==Set(),
    page(1,2,2,4,5,Set())==Set(9),
    // A gap between two selected labels consumes no lattice point.
    page(2,3,1,3,-1,Set())==Set(2,4,8)
  }
}
