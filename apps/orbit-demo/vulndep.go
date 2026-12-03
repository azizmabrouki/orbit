package main

// Temporary: links a module version with known fixable critical
// vulnerabilities to test the CI scan gate. Reverted before merge.
import _ "github.com/jackc/pgx/v5"
