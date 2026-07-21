package dbo4calendarius

import "github.com/dal-go/record"

type HappeningEntry = record.DataWithID[string, *HappeningDbo]
