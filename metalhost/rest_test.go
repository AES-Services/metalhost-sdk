package metalhost_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"connectrpc.com/connect"

	computev1 "github.com/AES-Services/metalhost-sdk/gen/go/metalhost/compute/v1"
	"github.com/AES-Services/metalhost-sdk/gen/go/metalhost/compute/v1/computev1connect"
	storagev1 "github.com/AES-Services/metalhost-sdk/gen/go/metalhost/storage/v1"
	"github.com/AES-Services/metalhost-sdk/gen/go/metalhost/storage/v1/storagev1connect"
	"github.com/AES-Services/metalhost-sdk/metalhost"
	"google.golang.org/protobuf/types/known/fieldmaskpb"
)

// The generated clients call the REST API, with their own encoding and with JSON.
func TestClientsCallTheRESTAPI(t *testing.T) {
	const project = "organizations/acme/projects/web"
	var seen, body string
	answer, status := "", http.StatusOK
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		seen, body = r.Method+" "+r.URL.RequestURI(), string(raw)
		if r.Header.Get("Authorization") != "Bearer mh_key" || r.Header.Get("Connect-Protocol-Version") != "" || (len(raw) > 0) != (r.Header.Get("Content-Type") == "application/vnd.metalhost.message+json") {
			t.Errorf("%s has the headers %v", seen, r.Header)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, answer)
	}))
	defer server.Close()
	config := metalhost.Config{Endpoint: server.URL, APIKey: "mh_key"}
	client := &http.Client{Transport: config.RoundTripper(nil)}
	for _, options := range [][]connect.ClientOption{nil, {connect.WithProtoJSON()}} {
		vms := computev1connect.NewComputeServiceClient(client, config.BaseURL(), options...)
		disks := storagev1connect.NewStorageServiceClient(client, config.BaseURL(), options...)

		answer, status = `{"virtualMachines":[{"name":"virtual-machines/y","vcpus":4}],"nextPageToken":"","fieldOfTheFuture":1}`, http.StatusOK
		list, err := vms.ListVirtualMachines(t.Context(), connect.NewRequest(&computev1.ListVirtualMachinesRequest{ProjectName: project, PageSize: 5}))
		if err != nil || len(list.Msg.GetVirtualMachines()) != 1 || list.Msg.GetVirtualMachines()[0].GetName() != "virtual-machines/y" {
			t.Fatalf("list: %v %v", list, err)
		}
		if want := "GET /v1/organizations/acme/projects/web/vms?pageSize=5"; seen != want {
			t.Errorf("list: %s, want %s", seen, want)
		}

		answer = `{"disk":{"name":"` + project + `/disks/d"}}`
		if _, err = disks.UpdateDisk(t.Context(), connect.NewRequest(&storagev1.UpdateDiskRequest{Disk: &storagev1.Disk{Name: project + "/disks/d"}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"display_name"}}})); err != nil {
			t.Fatal(err)
		}
		if want := "PATCH /v1/organizations/acme/projects/web/disks/d"; seen != want || body != `{"displayName":null}` {
			t.Errorf("update: %s %s, want %s", seen, body, want)
		}

		answer, status = `{"code":"not_found","message":"resource virtual-machines/z not found"}`, http.StatusNotFound
		_, err = vms.StartVirtualMachine(t.Context(), connect.NewRequest(&computev1.StartVirtualMachineRequest{Name: "virtual-machines/z"}))
		if connect.CodeOf(err) != connect.CodeNotFound || seen != "POST /v1/vms/z/start" {
			t.Errorf("start: %s: %v", seen, err)
		}
	}
}
