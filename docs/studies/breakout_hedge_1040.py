"""#1040 item 4: four studies on each coin's breakout rule set (BTC: flip + 25 % emergency; ETH: option A).
ATR sizing, a 200-day filter, an ATR stop and a weekly-structure filter, on the study's Python port
(breakout_hedge_sim.py, beside this file, PR #1038), patched at import for the size, the gate and the stop distance.
Usage: python3 -I docs/studies/breakout_hedge_1040.py btc_1d.csv eth_1d.csv  (Binance 1D: t,open,high,low,close)"""
import sys, math, os, types, statistics as stt
_here = os.path.dirname(os.path.abspath(__file__))
_s = open(os.path.join(_here, 'breakout_hedge_sim.py')).read()
for old, new in [
    ("        qty = p.qty_pct / 100 * cash / px", "        qty = SIZE(i) * cash / px"),
    ("        cap = ref * (1 - side * p.maxStopPct / 100)", "        cap = ref - side * STOPDIST(ref, p.maxStopPct)"),
    ("            es = (best if p.es_trail else entryPx) * (1 - pos * p.es_pct / 100)", "            es = entryPx - pos * esDist"),
    ("""                if hit and p.es_action == 'flip':
                    pos, entryPx, entryBar, best = -old, px, i, px
                    open_pos(i, -old, px)""", """                if hit and p.es_action == 'flip' and GATE(i, -old):
                    pos, entryPx, entryBar, best = -old, px, i, px
                    esDist = STOPDIST(px, p.es_pct)
                    open_pos(i, -old, px)"""),
    ("""            if side:
                pos, entryPx, entryBar, favCount, favRef, best = side, c, i, 0, NA, c""", """            if side and GATE(i, side):
                esDist = STOPDIST(c, p.es_pct)
                pos, entryPx, entryBar, favCount, favRef, best = side, c, i, 0, NA, c"""),
    ("    best = NA\n", "    best = NA; esDist = 0.0\n"),
]:
    assert _s.count(old) == 1, old[:60]
    _s = _s.replace(old, new, 1)
sp = types.ModuleType('study_port')
exec(compile(_s.replace("if __name__ == '__main__':", "if False:"), 'breakout_hedge_sim.py (patched)', 'exec'), sp.__dict__)

def load(path): return [b for b in sp.load(path) if b[0] < '2026-12-09']

def atr(bars, n=14):
    out=[math.nan]*len(bars); tr=[]
    for i,(t,o,h,l,c) in enumerate(bars):
        pc = bars[i-1][4] if i else c
        tr.append(max(h-l, abs(h-pc), abs(l-pc)))
        if i>=n-1: out[i]=sum(tr[i-n+1:i+1])/n
    return out

def sma(vals, n):
    out=[math.nan]*len(vals); s=0
    for i,v in enumerate(vals):
        s+=v
        if i>=n: s-=vals[i-n]
        if i>=n-1: out[i]=s/n
    return out

def weekly_trend(bars):
    """Per day: the structure of the completed weekly candles (Mon–Sun) — +1 higher high and higher low on 2/2 weekly swings, −1 lower both, else 0."""
    import datetime as d
    weeks=[]; idx=[]
    for i,(t,o,h,l,c) in enumerate(bars):
        wk=d.date.fromisoformat(t).isocalendar()[:2]
        if not weeks or weeks[-1][0]!=wk: weeks.append([wk,h,l,c])
        else: weeks[-1][1]=max(weeks[-1][1],h); weeks[-1][2]=min(weeks[-1][2],l); weeks[-1][3]=c
        idx.append(len(weeks)-1)
    H=[w[1] for w in weeks]; L=[w[2] for w in weeks]
    tr=[0]*len(weeks); highs=[]; lows=[]
    for j in range(len(weeks)):
        ph=sp.pivot(H,j,2,2,True); pl=sp.pivot(L,j,2,2,False)
        if ph is not None: highs.append(ph)
        if pl is not None: lows.append(pl)
        t=0
        if len(highs)>1 and len(lows)>1:
            if highs[-1]>highs[-2] and lows[-1]>lows[-2]: t=1
            elif highs[-1]<highs[-2] and lows[-1]<lows[-2]: t=-1
        tr[j]=t
    # a day sees only the weeks completed before its own week
    return [tr[idx[i]-1] if idx[i]>0 else 0 for i in range(len(bars))]

def metrics(curve, trades, a=None, b=None):
    pts=[(t,e) for t,e,_ in curve if (a is None or t>=a) and (b is None or t<b)]
    eq=[e for _,e in pts]; peak=eq[0]; mdd=0
    for e in eq: peak=max(peak,e); mdd=max(mdd,1-e/peak)
    yrs=len(eq)/365.25; cagr=(eq[-1]/eq[0])**(1/yrs)-1
    return cagr, mdd

def run(bars, coin, variant):
    A=atr(bars); C=[x[4] for x in bars]; S200=sma(C,200); W=weekly_trend(bars)
    atrpct=[A[i]/C[i] if not math.isnan(A[i]) else math.nan for i in range(len(bars))]
    base_size=0.5
    sp.SIZE=lambda i: base_size; sp.GATE=lambda i,side: True; sp.STOPDIST=lambda ref,pct: ref*pct/100
    kind,arg=variant
    if kind=='atrsize':
        def size(i):
            hist=[x for x in atrpct[max(0,i-365):i+1] if not math.isnan(x)]
            if len(hist)<30: return base_size
            return min(1.0, max(0.25, base_size*stt.median(hist)/atrpct[i]))
        sp.SIZE=size
    elif kind=='sma200':
        sp.GATE=lambda i,side: math.isnan(S200[i]) or (side==1 and C[i]>S200[i]) or (side==-1 and C[i]<S200[i])
    elif kind=='weekly':
        sp.GATE=lambda i,side: W[i]==0 or W[i]==side
    elif kind=='atrstop':
        # the stop distance: k × ATR(14) at the entry day (the cap for ETH, the emergency for BTC)
        def dist(ref,pct):
            i=STATE['i']; a=A[i] if not math.isnan(A[i]) else ref*pct/100
            return arg*a
        sp.STOPDIST=dist
    if coin=='eth': p=sp.Params(confirmUp=True,confirmDn=True,exitSwings=2,maxStopPct=15,mode='base')
    else: p=sp.Params(confirmUp=True,confirmDn=False,mode='sares',es_pct=25,es_action='flip')
    return sp.run(bars,p)

STATE={'i':0}
# the port's day index for the ATR stop: wrap pivot (called every bar with i first) to track i
_piv=sp.pivot
def piv(vals,i,l,r,high):
    STATE['i']=i; return _piv(vals,i,l,r,high)
sp.pivot=piv

VARIANTS=[('base',None),('atrsize',None),('sma200',None),('weekly',None),('atrstop',2),('atrstop',3),('atrstop',4)]
NAMES={'base':'the coin\'s rule set today','atrsize':'size by ATR (50 % × median ATR% ÷ ATR%, 25–100 %)','sma200':'200-day filter (shorts only under, longs only over)','weekly':'weekly-structure filter (2/2 weekly swings)','atrstop':'ATR stop'}
for coin,path in (('btc',sys.argv[1]),('eth',sys.argv[2])):
    bars=load(path)
    print(f"\n{coin.upper()} ({bars[0][0]}..{bars[-1][0]})")
    print(f"{'variant':52} {'CAGR':>6} {'DD':>6} {'C/DD':>5} | {'17-21 C/DD':>10} {'22-26 C/DD':>10} | {'short PF':>8} {'trades':>6}")
    for v in VARIANTS:
        tr,cv=run(bars,coin,v)
        c,d=metrics(cv,tr); c1,d1=metrics(cv,tr,None,'2022-01-01'); c2,d2=metrics(cv,tr,'2022-01-01',None)
        sh=[t for t in tr if t.side==-1]; g=sum(t.pnl for t in sh if t.pnl>0); lo=-sum(t.pnl for t in sh if t.pnl<0)
        name=NAMES[v[0]]+(f" {v[1]}×ATR14" if v[1] else '')
        print(f"{name:52} {c*100:5.1f}% {d*100:5.1f}% {c/d:5.2f} | {c1/d1:10.2f} {c2/d2:10.2f} | {g/lo if lo else float('inf'):8.2f} {len(tr):6d}")
