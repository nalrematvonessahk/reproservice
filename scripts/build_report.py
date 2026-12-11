"""Build docs/ReproService_Report_EN.docx from docs/ReproService_Report_EN.md.

The existing DOCX is used as the style template: its styles, page setup and footer are kept,
and its body is replaced by the title page, a contents field and the Markdown content.

Usage (from the repository root, needs python-docx):

    python scripts/build_report.py --date "11 December 2026"

Then open the DOCX in Word, update the contents field (F9) and export the PDF, or on Windows
run scripts/export_report.ps1, which does both.

Supported Markdown: '# ' and '## ' headings, paragraphs, '- ' and '1. ' lists, pipe tables,
and images written as ![Figure N — caption](relative/path.png) on their own line.
"""
import argparse
import copy
import datetime as dt
import re
from pathlib import Path

import docx
from docx.enum.text import WD_ALIGN_PARAGRAPH
from docx.oxml import OxmlElement
from docx.oxml.ns import qn
from docx.shared import Emu, Pt

ROOT = Path(__file__).resolve().parent.parent
MD = ROOT / 'docs' / 'ReproService_Report_EN.md'
DOCX = ROOT / 'docs' / 'ReproService_Report_EN.docx'
LOGO = ROOT / 'docs' / 'aitu-logo.png'

TEXT_WIDTH_DXA = 12240 - 1080 - 1080  # letter page minus the template margins
IMAGE_WIDTH_EMU = 6400800
BORDER_COLOR = 'D9D9D9'


def clear_body(document):
    body = document.element.body
    for el in list(body.iterchildren()):
        if el.tag != qn('w:sectPr'):
            body.remove(el)


def paragraph(document, text='', style=None, center=False, page_break=False, keep_next=False, size=None):
    p = document.add_paragraph(style=style)
    if text:
        run = p.add_run(text)
        if size:
            run.font.size = Pt(size)
    if center:
        p.alignment = WD_ALIGN_PARAGRAPH.CENTER
    if page_break:
        p.paragraph_format.page_break_before = True
    if keep_next:
        p.paragraph_format.keep_with_next = True
    return p


def title_line(document, text='', bold=False, after=0, before=0):
    """A centered 11 pt Times line of the university title page."""
    p = document.add_paragraph()
    p.alignment = WD_ALIGN_PARAGRAPH.CENTER
    p.paragraph_format.space_before = Pt(before / 20)
    p.paragraph_format.space_after = Pt(after / 20)
    if text:
        run = p.add_run(text)
        run.bold = bold
        run.font.name = 'Times'
        run.font.size = Pt(11)
    return p


def title_page(document, date):
    logo = document.add_paragraph()
    logo.alignment = WD_ALIGN_PARAGRAPH.CENTER
    logo.add_run().add_picture(str(LOGO), width=Emu(2000250))
    title_line(document, 'MINISTRY OF SCIENCE AND HIGHER EDUCATION OF THE REPUBLIC OF KAZAKHSTAN', bold=True, after=60)
    title_line(document, 'ASTANA IT UNIVERSITY', bold=True, after=60)
    title_line(document, 'School of Software Engineering', after=1500)
    title = title_line(document, after=80)
    run = title.add_run('Development of a Reproducible Testing Platform for Microservices with '
                        'Interaction Management and Failure Scenario Reduction.')
    run.font.name = 'Times'
    run.font.size = Pt(12)
    title_line(document, f'Project report, status as of {date}', after=60)
    title_line(document, 'The first pre-defense version (14 October 2026) is kept under the git tag pre-defense-1',
               after=1800)
    title_line(document, 'Group: SE-2416', after=160)
    title_line(document, 'Prepared by: Aldiyar Gaisa')
    title_line(document, 'Tamerlan Khassenov')
    title_line(document, 'Askhat Rakhmetollayev', after=160)
    title_line(document, 'Supervisor: Arailym Orazova, Senior-Lecturer', after=1200)
    title_line(document, 'Astana, 2026')


def contents(document):
    paragraph(document, 'Contents', style='TOC Heading', page_break=True)
    p = document.add_paragraph()
    run = p.add_run()
    for tag, attr, text in (('w:fldChar', 'begin', None), ('w:instrText', None, 'TOC \\o "1-1" \\h \\z \\u'),
                            ('w:fldChar', 'separate', None)):
        el = OxmlElement(tag)
        if attr:
            el.set(qn('w:fldCharType'), attr)
        if text:
            el.set(qn('xml:space'), 'preserve')
            el.text = text
        run._r.append(el)
    run2 = p.add_run('Update this field to show the contents.')
    end = OxmlElement('w:fldChar')
    end.set(qn('w:fldCharType'), 'end')
    run2._r.append(end)


def cell_borders(cell):
    tc_pr = cell._tc.get_or_add_tcPr()
    borders = OxmlElement('w:tcBorders')
    for side in ('top', 'left', 'bottom', 'right'):
        b = OxmlElement(f'w:{side}')
        b.set(qn('w:val'), 'single')
        b.set(qn('w:sz'), '4')
        b.set(qn('w:color'), BORDER_COLOR)
        borders.append(b)
    tc_pr.append(borders)


CHAR_DXA = 135  # approximate width of one 9 pt character, bold capitals included


def column_widths(rows):
    """Give every column room for its longest word, then share the rest by text length."""
    n = len(rows[0])
    floor = [0] * n
    weight = [0.0] * n
    for row in rows:
        for i, text in enumerate(row):
            longest = max((len(w) for w in text.split()), default=1)
            floor[i] = max(floor[i], (longest + 2) * CHAR_DXA)
            weight[i] = max(weight[i], min(len(text), 70))
    spare = TEXT_WIDTH_DXA - sum(floor)
    if spare <= 0:
        scale = TEXT_WIDTH_DXA / sum(floor)
        return [int(f * scale) for f in floor]
    total = sum(weight) or 1
    return [int(f + spare * w / total) for f, w in zip(floor, weight)]


def table(document, rows):
    widths = column_widths(rows)
    t = document.add_table(rows=len(rows), cols=len(rows[0]))
    t.autofit = False  # writes <w:tblLayout w:type="fixed"/>
    grid = t._tbl.tblGrid
    for col, w in zip(grid.findall(qn('w:gridCol')), widths):
        col.set(qn('w:w'), str(w))
    for r, row in enumerate(rows):
        tr_pr = t.rows[r]._tr.get_or_add_trPr()
        tr_pr.append(OxmlElement('w:cantSplit'))
        if r == 0:
            tr_pr.append(OxmlElement('w:tblHeader'))
        for c, text in enumerate(row):
            cell = t.cell(r, c)
            cell.width = Emu(widths[c] * 635)
            cell_borders(cell)
            p = cell.paragraphs[0]
            p.paragraph_format.space_before = Pt(1)
            p.paragraph_format.space_after = Pt(2)
            p.paragraph_format.line_spacing = 1.0
            run = p.add_run(text)
            run.font.size = Pt(9)
            run.bold = r == 0
    paragraph(document)


def image(document, path, caption):
    p = document.add_paragraph()
    p.paragraph_format.keep_with_next = True
    p.add_run().add_picture(str(path), width=Emu(IMAGE_WIDTH_EMU))
    paragraph(document, caption, style='Caption')


def split_row(line):
    return [c.strip() for c in line.strip().strip('|').split('|')]


def render(document, text):
    lines = text.splitlines()
    i = 0
    while i < len(lines):
        line = lines[i]
        if not line.strip():
            i += 1
            continue
        if line.startswith('# '):
            heading = line[2:].strip()
            if heading == 'Abstract':
                paragraph(document, heading, style='Heading 2')
            else:
                paragraph(document, heading, style='Heading 1', page_break=True)
        elif line.startswith('## '):
            paragraph(document, line[3:].strip(), style='Heading 2')
        elif line.startswith('|'):
            rows = []
            while i < len(lines) and lines[i].startswith('|'):
                if not re.fullmatch(r'\|[\s:|-]+\|?', lines[i].strip()):
                    rows.append(split_row(lines[i]))
                i += 1
            table(document, rows)
            continue
        elif m := re.fullmatch(r'!\[(.+)\]\((.+)\)', line.strip()):
            image(document, (MD.parent / m.group(2)).resolve(), m.group(1))
        elif line.startswith('- '):
            paragraph(document, line[2:].strip(), style='List Bullet')
        elif re.match(r'\d+\. ', line):
            paragraph(document, line.split('. ', 1)[1].strip(), style='List Number')
        elif line.startswith('['):
            paragraph(document, line.strip(), keep_next=False, size=9.5)
        else:
            paragraph(document, line.strip())
        i += 1


def main():
    ap = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    ap.add_argument('--date', required=True, help='status date printed on the title page')
    ap.add_argument('--template', default=str(DOCX))
    ap.add_argument('--out', default=str(DOCX))
    args = ap.parse_args()

    document = docx.Document(args.template)
    clear_body(document)
    title_page(document, args.date)
    contents(document)
    render(document, MD.read_text(encoding='utf-8'))

    props = document.core_properties
    props.title = 'ReproService Project Report'
    props.author = 'Tamerlan Khassenov; Aldiyar Gaisa; Askhat Rakhmetollayev'
    props.last_modified_by = 'Tamerlan Khassenov'
    props.modified = dt.datetime.now(dt.timezone.utc).replace(tzinfo=None, microsecond=0)
    props.revision = (props.revision or 1) + 1
    document.save(args.out)
    print(f'wrote {args.out}')


if __name__ == '__main__':
    main()
