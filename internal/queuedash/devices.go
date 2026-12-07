package queuedash

// DeviceView is one machine the queue's runs use, as the Running header
// shows it: this machine's slots, or a worker's.
type DeviceView struct {
	// Name is "local" or the worker's name.
	Name string `json:"name"`
	// Label is what the page calls it, such as "M4" or "Tower".
	Label string `json:"label"`
	// Used is how many of its Slots are taken.
	Used  int `json:"used"`
	Slots int `json:"slots"`
	// Down is true for a worker the dashboard's last probe could not reach.
	Down bool `json:"down,omitempty"`
}

// WorkerDevice is a worker as the workers file and the dashboard's last
// probe know it.
type WorkerDevice struct {
	Name  string
	Label string
	Slots int
	// Probed is true when a recent probe answered for it (Down or Held
	// set from it).
	Probed bool
	Down   bool
	// Held is how many of its slot locks live runs held at the probe, from
	// any repository, runs that kept this machine's slot included.
	Held int
}

// SetDevices gives the dashboard this machine's label and the workers it
// sends runs to, read on every poll. Without it the page counts this
// machine's slots only.
func (d *Dashboard) SetDevices(devices func() (string, []WorkerDevice)) {
	d.devices = devices
}

func (d *Dashboard) currentDevices(slots []QueueSlot) []DeviceView {
	if d.devices == nil {
		return []DeviceView{}
	}
	localLabel, workers := d.devices()
	if len(workers) == 0 {
		return []DeviceView{}
	}
	return buildDevices(localLabel, d.slotCount, slots, workers)
}

// buildDevices counts each machine's slots in use. This machine's are its
// numbered slots. A worker's are the larger of what its last probe found
// held and the runs the queue handed to it, since the probe is up to a few
// seconds old.
func buildDevices(localLabel string, slotCount int, slots []QueueSlot, workers []WorkerDevice) []DeviceView {
	local := DeviceView{Name: "local", Label: localLabel, Slots: slotCount}
	handed := map[string]int{}
	for _, s := range slots {
		if s.Worker == "" {
			local.Used++
			continue
		}
		handed[s.Worker]++
	}
	out := []DeviceView{local}
	for _, w := range workers {
		view := DeviceView{Name: w.Name, Label: w.Label, Slots: w.Slots, Used: handed[w.Label], Down: w.Probed && w.Down}
		if w.Probed && !w.Down && w.Held > view.Used {
			view.Used = w.Held
		}
		out = append(out, view)
	}
	return out
}
