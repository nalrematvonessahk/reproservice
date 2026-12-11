# Updates the contents field of docs/ReproService_Report_EN.docx and exports the PDF with Microsoft Word.
# Run from the repository root after scripts/build_report.py.
# -Author sets the document's "last modified by" field; Word's own user name is restored afterwards.
param([string]$Author = 'Tamerlan Khassenov')
$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
[string]$docx = Join-Path $root 'docs\ReproService_Report_EN.docx'
[string]$pdf = Join-Path $root 'docs\ReproService_Report_EN.pdf'
[string]$tmp = Join-Path $root 'docs\ReproService_Report_EN.updated.docx'  # ASCII path: Word can stall on some non-ASCII temp paths
[string]$lock = Join-Path $root 'docs\~$proService_Report_EN.docx'
if (Test-Path -LiteralPath $lock) {
    # Word would wait on a hidden "file in use" dialog.
    throw "Close the report in Word, or delete the stale lock file $lock, then run again."
}
$word = New-Object -ComObject Word.Application
$word.Visible = $false
$word.DisplayAlerts = 0
$userName = $word.UserName
$word.UserName = $Author
try {
    $doc = $word.Documents.Open($docx, $false, $false, $false)
    foreach ($toc in $doc.TablesOfContents) { $toc.Update() }
    $doc.ExportAsFixedFormat($pdf, 17)
    "pages: " + $doc.ComputeStatistics(2)
    # Saving over the open file can wait on a hidden dialog; save a copy and move it instead.
    $doc.SaveAs2([ref]$tmp, [ref]16)
    $doc.Close($false)
} finally {
    $word.UserName = $userName
    $word.Quit()
}
Move-Item -Force $tmp $docx
