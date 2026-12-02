package sender

// ReadQueueDepth reads the queue depth into the metrics once, as the watch loop does
// every heartbeat, so a test can read the gauge without racing the loop.
var ReadQueueDepth = (*Sender).readQueueDepth
