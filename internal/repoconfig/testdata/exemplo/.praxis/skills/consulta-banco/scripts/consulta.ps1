param([Parameter(Mandatory = $true)][string]$Sql)
# Read-only query against the test database; connection data comes from the environment.
$cs = "Server=$env:EXEMPLO_BANCO_SERVIDOR;User Id=$env:EXEMPLO_BANCO_USUARIO;Password=$env:EXEMPLO_BANCO_SENHA"
$conn = New-Object System.Data.SqlClient.SqlConnection $cs
$conn.Open()
$cmd = $conn.CreateCommand()
$cmd.CommandText = $Sql
$table = New-Object System.Data.DataTable
$table.Load($cmd.ExecuteReader())
$table | Format-Table -AutoSize
$conn.Close()
