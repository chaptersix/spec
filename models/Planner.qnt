// A refinement check for the portable one-owner Planner contract.
// Each step can advance time directly to any later tick, including after exhaustion.
// The reference ledger below uses explicit nominal -> actual pairs. It never
// reads the implementation's cursor, pending work or raw lookahead.
module Planner {
  pure val never = 20
  pure def first(xs: Set[int]): int =
    xs.fold(never, (a,b) => if (a<b) a else b)
  pure def later(a:int,b:int):int = if (a>b) a else b
  pure def raw(v:int): Set[int] =
    if (v==0) Set(0,3,5,8) else Set(1,4,6,9)
  pure def selected(v:int): Set[int] =
    raw(v).exclude(if (v==0) Set(3) else Set())
  // Use the largest legal draw for a four-tick exclusive jitter bound.
  pure def actual(v:int,n:int):int = {
    val following = first(raw(v).filter(x=>x>n))
    if (n==never) never else if (n+3<following) n+3 else following-1
  }
  pure def nominal(v:int,c:int):int = first(selected(v).filter(n=>n>c))
  pure def expected(v:int):Set[int] = if (v==0) Set(0,5,8) else Set(1,4,6,9)
  pure def fire(v:int,n:int):int =
    if (n==never) never else if (v==0)
      (if (n==0) 2 else if (n==5) 7 else 11)
    else (if (n==1) 3 else if (n==4) 5 else if (n==6) 8 else 12)

  var now:int
  var revision:int
  var cursor:int
  var checkpoint:int
  var pending:Set[int]
  var emitted:int
  var accepted:int
  var last:int
  var ordered:bool
  action init = all {
    now'=0, revision'=0, cursor'= -1, checkpoint'= -1,
    pending'=expected(0), emitted'=0, accepted'=0, last'= -1, ordered'=true
  }

  // One-result chunks. Failed writes restore the last committed cursor.
  // A changed spec supersedes old pending starts after the effective boundary.
  // A patch resubmits the identical spec and must preserve pending jitter.
  action applyOp(op,t) = {
    val n = nominal(revision,cursor)
    val due = actual(revision,n)
    val commit = (op=="wake" or op=="retry") and due<=t
    val replace = op=="change"
    val after = if (replace) later(cursor,t) else
      if (op=="restore" or op=="abort") checkpoint else
      if (op=="patch") cursor else if (commit) due else cursor
    val v = if (replace) 1-revision else revision
    val ref = first(pending)
    val consume = (op=="wake" or op=="retry") and fire(revision,ref)<=t
    all {
      now'=t, revision'=v, cursor'=after,
      checkpoint'=if (replace or commit) after else checkpoint,
      pending'=if (replace) expected(v).filter(x=>x>t)
        else if (consume) pending.exclude(Set(ref)) else pending,
      emitted'=if (commit) emitted+1 else emitted,
      accepted'=if (consume) accepted+1 else accepted,
      ordered'=(ordered and (not(commit) or (due>last and n==ref and due==fire(revision,ref)))),
      last'=if (commit) due else last
    }
  }
  action step = {
    nondet op = Set("wake","retry","patch","change","restore","abort").oneOf()
    nondet t = 0.to(13).oneOf()
    applyOp(op,later(now,t))
  }
  val preview = first(selected(revision).filter(n=>
    n>later(cursor,now-4) and actual(revision,n)>now))
  val correct = and {
    ordered, emitted==accepted,
    selected(revision).filter(n=>n>cursor)==pending,
    actual(revision,nominal(revision,cursor))==fire(revision,first(pending)),
    preview==first(pending.filter(n=>fire(revision,n)>now))
  }
  run pendingTest = init.then(applyOp("patch",1)).then(all {assert(correct),applyOp("wake",2)})
    .then(all {assert(correct and emitted==1),applyOp("restore",6)})
    .then(applyOp("retry",7)).then(applyOp("wake",12))
    .then(all {assert(correct and emitted==3 and pending==Set()),applyOp("wake",13)})
}
