# Both light palettes, computed in OKLCH so that every ink reads on the darkest ground it can sit on.
# Run from ~/.config/herdr-app: writes themes/, mine/claude/ and the glass in mine/paint.go. Then build.
import json,re,math
def rgb(h): return [int(h[i:i+2],16)/255 for i in (1,3,5)]
lin=lambda v:v/12.92 if v<=.04045 else ((v+.055)/1.055)**2.4
gam=lambda v:12.92*v if v<=.0031308 else 1.055*v**(1/2.4)-.055
def ok(L,C,H):
    a,b=C*math.cos(math.radians(H)),C*math.sin(math.radians(H))
    l,m,s=(L+.3963377774*a+.2158037573*b)**3,(L-.1055613458*a-.0638541728*b)**3,(L-.0894841775*a-1.291485548*b)**3
    c=[4.0767416621*l-3.3077115913*m+.2309699292*s,-1.2684380046*l+2.6097574011*m-.3413193965*s,-.0041960863*l-.7034186147*m+1.707614701*s]
    return '#'+''.join('%02x'%round(255*min(1,max(0,gam(max(0,v))))) for v in c)
def lum(h): r,g,b=map(lin,rgb(h)); return .2126*r+.7152*g+.0722*b
def con(a,b):
    a,b=sorted((lum(a),lum(b)),reverse=True); return (a+.05)/(b+.05)
def over(t,a,u): return '#'+''.join('%02x'%round(255*(x*a+y*(1-a))) for x,y in zip(rgb(t),rgb(u)))
# An ink of a hue, as light as it may be and still read on the paper.
def ink(C,H,paper,want):
    L=.75
    while con(ok(L,C,H),paper)<want: L-=.004
    return ok(L,C,H)
A=lambda h:'%02x'%h
P={
 # hue of the paper, of the rails, of the ink; the picture's darkest tone
 'dawn':dict(H=72,C=.024,RH=52,RC=.034,IH=25,IC=.035,dark='#775d73',accent=(.125,44),blue=(.13,262),amber=(.11,75),green=(.11,140),red=(.19,25),pink=(.15,340),teal=(.085,200)),
 'cloud9':dict(H=150,C=.014,RH=215,RC=.034,IH=215,IC=.035,dark='#4a8fae',accent=(.125,160),blue=(.14,255),amber=(.11,75),green=(.12,140),red=(.18,27),pink=(.15,315),teal=(.09,205)),
}
paint=open('mine/paint.go').read()
for n,p in P.items():
    paper=ok(.925,p['C'],p['H']); card=ok(.94,p['C']*.8,p['H']); rail=ok(.845,p['RC'],p['RH'])
    fg=ok(.235,p['IC'],p['IH'])
    sess,railA,cardA=0xf0,0xe4,0xee
    low=min((over(paper,sess/255,p['dark']),over(rail,railA/255,p['dark']),over(card,cardA/255,p['dark'])),key=lum) # the darkest ground text sits on
    sl=over(paper,sess/255,p['dark'])
    I=lambda k,w=5.2,g=low: ink(*p[k],g,w)
    acc=I('accent'); 
    f=f'themes/{n}.json'; t=json.load(open(f)); t['background']=paper; t['foreground']=fg; t['cursor']=acc
    t['selection']=ok(.83,.07,p['accent'][1])
    T=lambda k,w:ink(*p[k],sl,w)
    grey=lambda w:ink(p['IC'],p['IH'],sl,w)
    t['ansi']=[fg,T('red',6),T('green',6),T('amber',6),T('blue',6),T('pink',6),T('teal',6),grey(7),grey(5.5),T('red',5),T('green',5),T('amber',5),T('blue',5),T('pink',5),T('teal',5),fg]
    t['colors'].update(surface=card,canvas=ok(.885,p['RC']*.7,p['RH']),chrome=rail,popover=ok(.955,p['C']*.7,p['H']),raised=ok(.895,p['C']*1.3,p['H']),hover=ok(.87,p['C']*1.6,p['H']),selected=ok(.83,p['C']*2.2,p['H']),
      border=ok(.72,p['IC'],p['RH']),input=ink(p['IC']*.8,p['RH'],card,3.1),muted=ink(p['IC'],p['IH'],low,7),dim=ink(p['IC'],p['IH'],low,5.3),accent=acc,solid=acc,
      accent_foreground=ok(.975,.01,p['H']),solid_foreground=ok(.975,.01,p['H']),working=I('blue'),blocked=I('amber'),done=I('green'),idle=ink(p['IC'],p['IH'],low,3.3),unknown=ink(p['IC'],p['IH'],low,3.3))
    open(f,'w').write(json.dumps(t,indent=2)+'\n')
    f=f'mine/claude/{n}.json'; m=json.load(open(f)); o=m['overrides']; a=T('accent',5.5)
    o.update(clawd_body=a,claude=a,claudeShimmer=T('accent',4.6),promptBorder=a,promptBorderShimmer=T('accent',4.6),autoAccept=a,planMode=T('amber',5.5),permission=T('amber',5.5),permissionShimmer=T('amber',4.6),
      bashBorder=T('blue',5.5),suggestion=T('blue',5.5),remember=T('teal',5.5),success=T('green',5.5),warning=T('amber',5.5),error=T('red',5.5),text=fg,secondaryText=grey(7),subtle=grey(5.5),
      userMessageBackground=ok(.85,.05,62 if n=='dawn' else 160),diffAdded=ok(.87,.06,145),diffRemoved=ok(.85,.05,25),diffAddedWord=ok(.78,.11,145),diffRemovedWord=ok(.75,.1,25))
    open(f,'w').write(json.dumps(m,indent=2)+'\n')
    paint=re.sub(r'("%s": +\{"[^"]+", )"#\w+", "#\w+", "#\w+"\}'%n,lambda x:x.group(1)+'"%s%s", "%s%s", "%s"}'%(rail,A(railA),paper,A(sess),t['colors']['border']+'ff'),paint)
    c=t['colors']; print(n,'ground',low,{k:round(con(c[k],low),1) for k in('muted','dim','accent','working','blocked','done','idle')},'text',round(con(fg,sl),1),'rail/paper',round(con(rail,paper),2),'on button',round(con(c['solid'],c['solid_foreground']),1),'on msg',round(con(fg,o['userMessageBackground']),1),round(con(grey(7),o['userMessageBackground']),1),'diffs',[round(con(fg,o[k]),1) for k in o if k.startswith('diff')])
open('mine/paint.go','w').write(paint)
