# Draws Pan's (god of shepherds) four moods into a folder: python3 -I draw.py <folder>
# Their size is the one they are shown at (40): a bigger picture is scaled down roughly.
# No background. Curved ridged ram horns, wild curly hair, pointed satyr ears, an Arcadian
# laurel wreath (emerald like Umbra; amber when he needs you), a pointed shepherd beard,
# and a tiny syrinx (panpipes) at the collar. His eyes tell his mood.
import sys

INK = '#0d1411'

PALETTE = {
    'normal': dict(
        skin='#ebd5b6', dim='#c59d76', nose='#d6b089',
        hair='#5a3e2c', hair_hi='#76553e', beard='#493223', beard_hi='#674934',
        horn='#cbb289', horn_dk='#8e7550', horn_hi='#ead9bc',
        leaf='#34a876', leaf_dk='#217551', leaf_hi='#56c996', berry='#dfb96b',
        pipe='#d9b468', pipe_dk='#9f7a38', pipe_hi='#f0d594', band='#4c3424',
        white='#f8f1e4', lip='#7e4434',
    ),
    'blocked': dict(
        skin='#ebd5b6', dim='#c59d76', nose='#d6b089',
        hair='#5a3e2c', hair_hi='#76553e', beard='#493223', beard_hi='#674934',
        horn='#cbb289', horn_dk='#8e7550', horn_hi='#ead9bc',
        leaf='#e0a63c', leaf_dk='#a87219', leaf_hi='#f4ca6c', berry='#f8e0a0',
        pipe='#d9b468', pipe_dk='#9f7a38', pipe_hi='#f0d594', band='#4c3424',
        white='#f8f1e4', lip='#7e4434',
    ),
    'off': dict(
        skin='#8f8b84', dim='#706c66', nose='#7d7973',
        hair='#4a4743', hair_hi='#5e5a55', beard='#3e3b38', beard_hi='#524e4a',
        horn='#7a756c', horn_dk='#534f49', horn_hi='#948f85',
        leaf='#5b6661', leaf_dk='#434b47', leaf_hi='#707c76', berry='#8a857c',
        pipe='#7c766c', pipe_dk='#59544d', pipe_hi='#969086', band='#3a3633',
        white='#bdb8b0', lip='#554f4b',
    ),
}

# Sweeping curved goat/ram horns (left side; mirrored for right).
HORN_LEFT = 'M21 20C14 14.5 9 10 11 4.5C13 0.8 18.8 1.2 21.8 4.2C18.5 4.2 15.8 5.6 15.2 8.2C14.7 10.6 17.5 13.8 24.5 18.2Z'
HORN_LEFT_HI = 'M12.2 5.2C14 2.6 18 2.4 20.6 4.2'
HORN_RIDGES = [
    'M16.2 15.5C17.8 13.6 19.6 13 21.4 13.6',
    'M13.5 12.2C15.2 10.6 17 10.3 18.6 11.2',
    'M11.6 8.6C13.4 7.4 15.2 7.4 16.6 8.6',
]

# Pointed satyr ear (left side; mirrored for right).
EAR_LEFT = 'M18.6 30.8L10.6 28.4L14.2 35.6L18.8 36.2Z'
EAR_LEFT_IN = 'M17.2 31.8L12.8 30.4L15 34.2Z'

# Wild curly shepherd hair framing the temples and crown.
HAIR_BACK = (
    'M19.5 18.5C14.5 19.5 12 24 13 29.5C11.5 32.5 12 37 15 39.5'
    'C15.5 42.5 17 45 19.5 46.5L21 25Z'
)
HAIR_TOP = (
    'M18 23.5C17.5 17.5 21.5 13.5 26 14C28.5 10.8 35.5 10.8 38 14'
    'C42.5 13.5 46.5 17.5 46 23.5C41 21 23 21 18 23.5Z'
)
FACE = 'M19.5 24H44.5V37.2C44.5 44.5 39.5 49.6 35.6 52.6C33.6 54.1 30.4 54.1 28.4 52.6C24.5 49.6 19.5 44.5 19.5 37.2Z'

# Pointed Arcadian beard + curling moustache.
BEARD = (
    'M20.2 39.8C22 44.5 25.5 47.8 29.2 50.8C30.4 53.5 31.2 56.5 32 58.6'
    'C32.8 56.5 33.6 53.5 34.8 50.8C38.5 47.8 42 44.5 43.8 39.8'
    'C41.2 42.2 37.8 43.2 32 43.2C26.2 43.2 22.8 42.2 20.2 39.8Z'
)
MOUSTACHE = 'M32 42.2C29.4 40.6 25.8 41.2 23.8 43.6C26.6 43.8 29.8 43.4 32 42.2C34.2 43.4 37.4 43.8 40.2 43.6C38.2 41.2 34.6 40.6 32 42.2Z'

# Laurel leaves fanning left/right across the brow.
LEAVES_LEFT = [
    ('M20 22.8C16.2 19.4 16.4 15.8 19.8 16.2C21.2 18.2 21.4 20.6 20 22.8Z', 'leaf_dk'),
    ('M23.8 22.4C21.4 18.2 22.8 14.6 25.8 15.8C26.5 18 25.8 20.6 23.8 22.4Z', 'leaf'),
    ('M28 22.2C26.6 17.8 28.4 14.8 31.2 16.6C31.2 18.8 30 20.8 28 22.2Z', 'leaf_hi'),
]

# Eyes (left eye; mirrored for right). Pupils look the same way.
EYES = {
    'idle': (
        'M22.4 33.8C24.3 31.4 27.6 31.5 29.2 34.1C27 35.8 24.3 35.7 22.4 33.8Z',
        'M21 33.9C23.8 30.8 27.8 31 29.5 34',
        26.1, 33.7, 1.45,
    ),
    'working': (
        'M22.4 34C24.4 32.6 27.6 32.7 29.2 34.3C27 35.5 24.3 35.4 22.4 34Z',
        'M21 33.2C23.8 31.6 27.8 31.8 29.8 34',
        26.9, 34.0, 1.2,
    ),
    'blocked': (
        'M22 33.8C23.8 30.2 27.9 30.4 29.4 34.2C27.2 36.6 24.2 36.4 22 33.8Z',
        'M20.6 33.8C23.4 29.4 28 29.6 29.7 33.8',
        25.8, 33.4, 1.65,
    ),
}


def syrinx(c):
    # Five graduated reed pipes tucked at the lower-right collar.
    heights = [11.5, 10.0, 8.6, 7.2, 5.8]
    pipes = []
    x0 = 37.5
    for i, h in enumerate(heights):
        x = x0 + i * 3.1
        y = 50.0
        fill = c['pipe_hi'] if i == 0 else (c['pipe'] if i % 2 == 1 else c['pipe_dk'])
        pipes.append(f'<rect x="{x:.1f}" y="{y:.1f}" width="2.6" height="{h:.1f}" rx="0.8" fill="{fill}" stroke="{INK}" stroke-width="0.6"/>')
        pipes.append(f'<rect x="{x + 0.55:.2f}" y="{y + 0.4:.1f}" width="1.5" height="1.1" rx="0.4" fill="{INK}"/>')
    # Leather/bronze binding strap.
    pipes.append(f'<rect x="{x0 - 0.6:.1f}" y="53.1" width="16.4" height="2.2" rx="0.9" fill="{c["band"]}"/>')
    pipes.append(f'<line x1="{x0 - 0.2:.1f}" y1="53.9" x2="{x0 + 15.2:.1f}" y2="53.9" stroke="{c["berry"]}" stroke-width="0.7" stroke-linecap="round"/>')
    return '<g transform="rotate(-12 45 55)">' + ''.join(pipes) + '</g>'


def horns_and_ears(c):
    left_horn = (
        f'<path d="{HORN_LEFT}" fill="{c["horn"]}" stroke="{INK}" stroke-width="0.9" stroke-linejoin="round"/>'
        f'<path d="{HORN_LEFT_HI}" stroke="{c["horn_hi"]}" stroke-width="1.4" stroke-linecap="round"/>'
        + ''.join(f'<path d="{r}" stroke="{c["horn_dk"]}" stroke-width="1.2" stroke-linecap="round"/>' for r in HORN_RIDGES)
    )
    left_ear = (
        f'<path d="{EAR_LEFT}" fill="{c["skin"]}" stroke="{INK}" stroke-width="0.8" stroke-linejoin="round"/>'
        f'<path d="{EAR_LEFT_IN}" fill="{c["dim"]}"/>'
    )
    return (
        f'{left_horn}<g transform="matrix(-1 0 0 1 64 0)">{left_horn}</g>'
        f'{left_ear}<g transform="matrix(-1 0 0 1 64 0)">{left_ear}</g>'
    )


def wreath(c):
    left = ''.join(f'<path d="{d}" fill="{c[k]}" stroke="{INK}" stroke-width="0.7" stroke-linejoin="round"/>' for d, k in LEAVES_LEFT)
    band = f'<path d="M18.6 22.8C25.5 24.4 38.5 24.4 45.4 22.8" stroke="{c["leaf_dk"]}" stroke-width="2.1" stroke-linecap="round"/>'
    berries = (
        f'<circle cx="24.8" cy="22.8" r="1.45" fill="{c["berry"]}"/>'
        f'<circle cx="32" cy="23.4" r="1.7" fill="{c["berry"]}"/>'
        f'<circle cx="39.2" cy="22.8" r="1.45" fill="{c["berry"]}"/>'
    )
    return f'{left}<g transform="matrix(-1 0 0 1 64 0)">{left}</g>{band}{berries}'


def eyes_svg(mood, c):
    if mood not in EYES:
        # Peaceful closed statue lids.
        lid = 'M22 33.8C24.4 35.8 27.6 35.8 29.4 33.8'
        return (
            f'<path d="{lid}" stroke="{INK}" stroke-width="2.1" stroke-linecap="round"/>'
            f'<path d="{lid}" stroke="{INK}" stroke-width="2.1" stroke-linecap="round" transform="matrix(-1 0 0 1 64 0)"/>'
        )
    white, lid, px, py, r = EYES[mood]
    one = (
        f'<path d="{white}" fill="{c["white"]}"/>'
        f'<path d="{lid}" stroke="{INK}" stroke-width="2.2" stroke-linecap="round"/>'
    )
    brows = (
        f'<path d="M21 29.2C24 27.7 27.6 28.4 29.8 30.1" stroke="{c["hair"]}" stroke-width="1.9" stroke-linecap="round"/>'
        f'<path d="M21 29.2C24 27.7 27.6 28.4 29.8 30.1" stroke="{c["hair"]}" stroke-width="1.9" stroke-linecap="round" transform="matrix(-1 0 0 1 64 0)"/>'
    )
    pupil = lambda cx: f'<circle cx="{cx:.1f}" cy="{py}" r="{r}" fill="{INK}"/>'
    return f'{one}<g transform="matrix(-1 0 0 1 64 0)">{one}</g>{pupil(px)}{pupil(px + 12.2)}{brows}'


def face(mood):
    c = PALETTE['blocked' if mood == 'blocked' else ('off' if mood == 'off' else 'normal')]
    return f'''<svg xmlns="http://www.w3.org/2000/svg" width="40" height="40" viewBox="0 0 64 64" fill="none">
<g transform="rotate(-4 32 32)">
{horns_and_ears(c)}
<path d="{HAIR_BACK}" fill="{c["hair"]}"/>
<path d="{HAIR_BACK}" fill="{c["hair"]}" transform="matrix(-1 0 0 1 64 0)"/>
<path d="{FACE}" fill="{c["skin"]}" stroke="{INK}" stroke-width="0.9"/>
<path d="M19.8 24H44.2V31.6C40 33.4 36 33.1 32 31.8C28 33.1 24 33.4 19.8 31.6Z" fill="{c["dim"]}" fill-opacity="0.55"/>
<path d="M32 31.5V39.2C31.2 40 30.3 40 29.8 39.4" stroke="{c["nose"]}" stroke-width="1.6" stroke-linecap="round"/>
<path d="{HAIR_TOP}" fill="{c["hair"]}"/>
<path d="M24 16.5C27.5 13 36.5 13 40 16.5" stroke="{c["hair_hi"]}" stroke-width="2" stroke-linecap="round"/>
{eyes_svg(mood, c)}
<path d="{BEARD}" fill="{c["beard"]}" stroke="{INK}" stroke-width="0.8" stroke-linejoin="round"/>
<path d="M29.4 48.2C30.4 51.6 31.2 54.4 32 56.2" stroke="{c["beard_hi"]}" stroke-width="1.3" stroke-linecap="round"/>
<path d="M34.6 48.2C33.6 51.6 32.8 54.4 32 56.2" stroke="{c["beard_hi"]}" stroke-width="1.3" stroke-linecap="round"/>
<path d="{MOUSTACHE}" fill="{c["beard"]}"/>
<path d="M28.4 44.8C30.8 46.2 33.2 46.2 35.6 44.8" stroke="{c["lip"]}" stroke-width="1.4" stroke-linecap="round"/>
{wreath(c)}
{syrinx(c)}
</g>
</svg>
'''


MOODS = {mood: face(mood) for mood in ('idle', 'working', 'blocked', 'off')}

if __name__ == '__main__':
    for name, picture in MOODS.items():
        with open(f'{sys.argv[1]}/{name}.svg', 'w') as f:
            f.write(picture)
