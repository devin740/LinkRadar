# Render at twice the NSIS wizard pane resolution for high-DPI displays.
param([Parameter(Mandatory)][string]$OutputFile)
Add-Type -AssemblyName System.Drawing
$canvas = [Drawing.Bitmap]::new(328,628,[Drawing.Imaging.PixelFormat]::Format24bppRgb)
$graphics = [Drawing.Graphics]::FromImage($canvas)
$brand = [Drawing.Icon]::new("$PSScriptRoot/LinkRadar.ico",96,96)
$accent = [Drawing.SolidBrush]::new([Drawing.Color]::FromArgb(255,92,27))
$orbit = [Drawing.Pen]::new([Drawing.Color]::FromArgb(204,91,44),2)
$font = [Drawing.Font]::new('Segoe UI',34,[Drawing.FontStyle]::Bold,[Drawing.GraphicsUnit]::Pixel)
$small = [Drawing.Font]::new('Segoe UI',23,[Drawing.FontStyle]::Regular,[Drawing.GraphicsUnit]::Pixel)
try {
 $graphics.SmoothingMode = [Drawing.Drawing2D.SmoothingMode]::AntiAlias
 $graphics.TextRenderingHint = [Drawing.Text.TextRenderingHint]::AntiAliasGridFit
 $graphics.Clear([Drawing.Color]::FromArgb(24,24,27))
 $graphics.DrawIcon($brand,[Drawing.Rectangle]::new(40,48,92,92))
 $graphics.DrawString('LinkRadar',$font,[Drawing.Brushes]::White,38,152)
 $graphics.DrawString('DESKTOP',$small,$accent,42,205)
 foreach ($radius in 55,110,165,220,275) {
  $graphics.DrawEllipse($orbit,229-$radius,553-$radius,2*$radius,2*$radius)
 }
 $graphics.FillEllipse($accent,212,536,34,34)
 $graphics.FillEllipse($accent,90,445,14,14)
 $graphics.FillEllipse($accent,273,333,12,12)
 $graphics.FillEllipse($accent,114,547,10,10)
 $canvas.Save($OutputFile,[Drawing.Imaging.ImageFormat]::Bmp)
} finally {
 foreach ($obj in $small,$font,$orbit,$accent,$brand,$graphics,$canvas) { $obj.Dispose() }
}
