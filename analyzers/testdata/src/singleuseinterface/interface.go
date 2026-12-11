package singleuseinterface

type once interface{ Read() int } // want ".+"
func ReadOnce(x once) int { return x.Read() }

type many interface{ Read() int }
func ReadMany(x many) int { return x.Read() }

type never interface{ Read() int }

type Exported interface{ Read() int }
func ReadExported(x Exported) int { return x.Read() }
