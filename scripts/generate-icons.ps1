#Requires -Version 5.1
$ErrorActionPreference = "Stop"
Add-Type -AssemblyName System.Drawing

$repo = Split-Path -Parent $PSScriptRoot
$build = Join-Path $repo "cmd\openxmaker-desktop\build"
$windows = Join-Path $build "windows"
$artwork = Join-Path $repo "artwork"
New-Item -ItemType Directory -Force -Path $artwork | Out-Null

function New-OpenXMakerBitmap([int]$size) {
    $bmp = New-Object System.Drawing.Bitmap $size, $size
    $g = [System.Drawing.Graphics]::FromImage($bmp)
    $g.SmoothingMode = [System.Drawing.Drawing2D.SmoothingMode]::AntiAlias
    $g.Clear([System.Drawing.Color]::Transparent)
    $scale = $size / 256.0

    $bg = New-Object System.Drawing.SolidBrush ([System.Drawing.Color]::FromArgb(255, 18, 22, 28))
    $panel = New-Object System.Drawing.SolidBrush ([System.Drawing.Color]::FromArgb(255, 27, 33, 43))
    $blue = New-Object System.Drawing.SolidBrush ([System.Drawing.Color]::FromArgb(255, 59, 130, 246))
    $lite = New-Object System.Drawing.SolidBrush ([System.Drawing.Color]::FromArgb(255, 126, 176, 255))
    $amber = New-Object System.Drawing.SolidBrush ([System.Drawing.Color]::FromArgb(255, 240, 179, 90))

    $g.FillRectangle($bg, 0, 0, $size, $size)
    $inset = [Math]::Max(1, [int](18 * $scale))
    $g.FillRectangle($panel, $inset, $inset, $size - 2 * $inset, $size - 2 * $inset)

    function Fill-Bar($brush, $x, $y, $w, $h) {
        $rx = [int][Math]::Round($x * $scale)
        $ry = [int][Math]::Round($y * $scale)
        $rw = [Math]::Max(1, [int][Math]::Round($w * $scale))
        $rh = [Math]::Max(1, [int][Math]::Round($h * $scale))
        $g.FillRectangle($brush, $rx, $ry, $rw, $rh)
    }

    $bars = @(
        @(46, 58), @(62, 82), @(78, 106), @(110, 120), @(142, 106), @(158, 82), @(174, 58),
        @(46, 182), @(62, 158), @(78, 134), @(142, 134), @(158, 158), @(174, 182)
    )
    foreach ($bar in $bars) {
        Fill-Bar $blue $bar[0] $bar[1] 36 16
        Fill-Bar $lite ($bar[0] + 4) ($bar[1] + 2) 28 4
    }

    $nozzle = @(
        (New-Object System.Drawing.Point ([int](128 * $scale)), ([int](36 * $scale))),
        (New-Object System.Drawing.Point ([int](140 * $scale)), ([int](56 * $scale))),
        (New-Object System.Drawing.Point ([int](116 * $scale)), ([int](56 * $scale)))
    )
    $g.FillPolygon($amber, $nozzle)
    Fill-Bar $amber 122 54 12 10

    $g.Dispose()
    $bg.Dispose(); $panel.Dispose(); $blue.Dispose(); $lite.Dispose(); $amber.Dispose()
    return $bmp
}

function Get-PngBytes([System.Drawing.Bitmap]$bmp) {
    $ms = New-Object System.IO.MemoryStream
    $bmp.Save($ms, [System.Drawing.Imaging.ImageFormat]::Png)
    return , $ms.ToArray()
}

function Get-IconDibBytes([System.Drawing.Bitmap]$bmp) {
    $width = $bmp.Width
    $height = $bmp.Height
    $xorStride = $width * 4
    $andStride = [int][Math]::Ceiling($width / 32.0) * 4
    $headerSize = 40
    $xorSize = $xorStride * $height
    $andSize = $andStride * $height
    $ms = New-Object System.IO.MemoryStream
    $bw = New-Object IO.BinaryWriter $ms
    $bw.Write([int32]$headerSize)
    $bw.Write([int32]$width)
    $bw.Write([int32]($height * 2))
    $bw.Write([uint16]1)
    $bw.Write([uint16]32)
    $bw.Write([int32]0)
    $bw.Write([int32]$xorSize)
    $bw.Write([int32]0)
    $bw.Write([int32]0)
    $bw.Write([int32]0)
    $bw.Write([int32]0)
    for ($y = $height - 1; $y -ge 0; $y--) {
        for ($x = 0; $x -lt $width; $x++) {
            $c = $bmp.GetPixel($x, $y)
            $bw.Write([byte]$c.B)
            $bw.Write([byte]$c.G)
            $bw.Write([byte]$c.R)
            $bw.Write([byte]$c.A)
        }
    }
    for ($y = $height - 1; $y -ge 0; $y--) {
        $row = New-Object byte[] $andStride
        $bw.Write($row)
    }
    $bw.Flush()
    return , $ms.ToArray()
}

$sizes = @(16, 24, 32, 48, 256)
$pngs = @{}
$dibs = @{}
foreach ($size in $sizes) {
    $bmp = New-OpenXMakerBitmap $size
    $pngs[$size] = Get-PngBytes $bmp
    $dibs[$size] = Get-IconDibBytes $bmp
    if ($size -eq 256) {
        $bmp.Save((Join-Path $build "appicon.png"), [System.Drawing.Imaging.ImageFormat]::Png)
        $bmp.Save((Join-Path $artwork "openxmaker-logo.png"), [System.Drawing.Imaging.ImageFormat]::Png)
    }
    $bmp.Dispose()
}

$preview = New-Object System.Drawing.Bitmap 420, 140
$pg = [System.Drawing.Graphics]::FromImage($preview)
$pg.Clear([System.Drawing.Color]::FromArgb(255, 18, 22, 28))
$x = 16
foreach ($size in @(16, 32, 48, 256)) {
    $src = [System.Drawing.Image]::FromStream((New-Object System.IO.MemoryStream (, $pngs[$size])))
    $draw = [Math]::Min($size, 112)
    $pg.DrawImage($src, $x, 14, $draw, $draw)
    $src.Dispose()
    $x += $draw + 16
}
$previewPath = Join-Path $artwork "openxmaker-logo-preview.png"
$preview.Save($previewPath, [System.Drawing.Imaging.ImageFormat]::Png)
$pg.Dispose()
$preview.Dispose()

$icoPath = Join-Path $windows "icon.ico"
$fs = [IO.File]::Create($icoPath)
$bw = New-Object IO.BinaryWriter $fs
$bw.Write([uint16]0)
$bw.Write([uint16]1)
$bw.Write([uint16]$sizes.Count)
$offset = 6 + (16 * $sizes.Count)
foreach ($size in $sizes) {
    $data = $dibs[$size]
    $bw.Write([byte]($(if ($size -ge 256) { 0 } else { $size })))
    $bw.Write([byte]($(if ($size -ge 256) { 0 } else { $size })))
    $bw.Write([byte]0)
    $bw.Write([byte]0)
    $bw.Write([uint16]1)
    $bw.Write([uint16]32)
    $bw.Write([uint32]$data.Length)
    $bw.Write([uint32]$offset)
    $offset += $data.Length
}
foreach ($size in $sizes) {
    $bw.Write([byte[]]$dibs[$size])
}
$bw.Flush()
$bw.Close()
$fs.Close()

Write-Output "Wrote $icoPath"
Write-Output "Wrote $(Join-Path $build 'appicon.png')"
Write-Output "Wrote $previewPath"
