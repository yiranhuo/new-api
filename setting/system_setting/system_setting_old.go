package system_setting

var ServerAddress = "http://localhost:3000"
var WorkerUrl = ""
var WorkerValidKey = ""
var WorkerAllowHttpImageRequestEnabled = false
var ExternalAPIToken = ""

func EnableWorker() bool {
	return WorkerUrl != ""
}
