$ErrorActionPreference = 'Stop'
$verification = Join-Path $PSScriptRoot 'verify.py'
python -B $verification
exit $LASTEXITCODE
