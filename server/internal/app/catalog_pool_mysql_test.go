package app

import (
	"testing"
	"time"
)

func TestMySQLCatalogReadsReuseCoreTransactionWithOneConnection(t *testing.T) {
	s,_:=mysqlTestServers(t)
	s.Pool().SetMaxOpenConns(1)
	s.Pool().SetMaxIdleConns(1)
	c:=account(t,s,id("pool")+"@integration.test")
	started:=time.Now()
	w:=call(t,s,"POST","/api/v1/interviews",map[string]any{"consent":true,"codingEnabled":true,"questionCount":3,"mode":"FORMAL"},c,false)
	mustStatus(t,w,200)
	i:=value[Interview](t,w)
	mustStatus(t,call(t,s,"GET","/api/v1/problems/"+i.ProblemID,nil,c,false),200)
	if time.Since(started)>3*time.Second {t.Fatal("catalog lookup blocked on a second pool connection")}
}
