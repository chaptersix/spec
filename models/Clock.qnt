// Three periods, each containing two high units of two low ticks.
// A coarse frequency expands both selectors. At the middle frequency
// the high selector limits and the low selector expands. At the finest
// frequency both limit. A gap removes up to two civil labels from tick 5.
// The model tests selection and pagination independently of the parser,
// including masks that would not be accepted with the given DTSTART.
module Clock {
  pure val labels = 0.to(11)
  pure val bits = 0.to(1)
  pure def utc(w:int,g:int):int = if (w<5) w else w-g
  pure def unit(w:int,f:int):int = if (f==0) w/4 else if (f==1) w/2 else w

  // Enumerate every wall label. The active interval phase belongs to
  // DTSTART's enclosing unit, even if the anchor is inside that unit.
  pure def oracle(a:int,f:int,d:int,h:Set[int],l:Set[int],g:int,p:int,n:int,c:int):Set[int] = {
    val candidates = labels.filter(w =>
      unit(w,f)>=unit(a,f) and (unit(w,f)-unit(a,f))%d==0 and
      h.contains((w/2)%2) and l.contains(w%2) and (w<5 or w>=5+g))
    val selected = candidates.filter(w => {
      val same = candidates.filter(v => v/4==w/4)
      w>=a and (p==0 or
        (p>0 and same.filter(v=>v<=w).size()==p) or
        (p<0 and same.filter(v=>v>=w).size()== -p))
    })
    selected.filter(w=>selected.filter(v=>v<w).size()<n and utc(w,g)>c).map(w=>utc(w,g))
  }

  // Expand the two masks as a product within each period. Test whether
  // its date, high unit or exact tick lies on the anchored progression.
  // Skip the gap before taking a positional rank within the period.
  pure def period(b:int,a:int,f:int,d:int,h:Set[int],l:Set[int],g:int,p:int):Set[int] = {
    val start = unit(a,f)
    val selected = h.map(i=>l.map(j=>4*b+2*i+j)).flatten().filter(w=>{
      val offset = if (f==0) b-start else if (f==1) w/2-start else w-start
      offset>=0 and offset/d*d==offset and not(5<=w and w<5+g)
    })
    val rank = if (p<0) selected.size()+p else p-1
    selected.filter(w=>w>=a and (p==0 or selected.filter(v=>v<w).size()==rank))
  }

  // Seek from the cursor, charging the size of every earlier period to
  // COUNT. A cursor inside a period still consumes its earlier matches.
  pure def page(a:int,f:int,d:int,h:Set[int],l:Set[int],g:int,p:int,n:int,c:int):Set[int] = {
    val x = period(0,a,f,d,h,l,g,p)
    val y = period(1,a,f,d,h,l,g,p)
    val z = period(2,a,f,d,h,l,g,p)
    val floor = if (c<4) c+1 else c+1+g
    x.union(y).union(z).filter(w=>{
      val prefix = if (w<4) 0 else if (w<8) x.size() else x.size()+y.size()
      val here = if (w<4) x else if (w<8) y else z
      w>=floor and here.filter(v=>v<w).size()<n-prefix
    }).map(w=>utc(w,g))
  }

  var anchor:int
  var frequency:int
  var interval:int
  var high:Set[int]
  var low:Set[int]
  var jump:int
  var position:int
  var limit:int
  var cursor:int
  action init = {
    nondet a = 0.to(3).oneOf()
    nondet f = 0.to(2).oneOf()
    nondet d = 1.to(3).oneOf()
    nondet h = bits.powerset().oneOf()
    nondet l = bits.powerset().oneOf()
    nondet g = 0.to(2).oneOf()
    nondet p = (if (f==0) (-2).to(2) else Set(0)).oneOf()
    nondet n = 1.to(12).oneOf()
    nondet c = (-1).to(11).oneOf()
    all {anchor'=a,frequency'=f,interval'=d,high'=h,low'=l,jump'=g,position'=p,limit'=n,cursor'=c}
  }
  action step = init
  val correct = oracle(anchor,frequency,interval,high,low,jump,position,limit,cursor) ==
    page(anchor,frequency,interval,high,low,jump,position,limit,cursor)
  run selectionTest = and {
    page(1,0,2,bits,bits,0,0,5,-1)==Set(1,2,3,8,9),
    page(1,1,2,bits,bits,0,0,5,-1)==Set(1,4,5,8,9),
    page(1,2,2,bits,bits,0,0,5,-1)==Set(1,3,5,7,9),
    page(0,1,1,Set(0),bits,1,0,5,3)==Set(4,7,8),
    page(1,0,1,bits,bits,2,2,2,1)==Set(5),
    page(2,0,1,bits,bits,2,-2,2,2)==Set(4)
  }
}
