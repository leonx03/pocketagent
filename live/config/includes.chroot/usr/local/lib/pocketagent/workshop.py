#!/usr/bin/env python3
"""The hardware workshop behind pa-workshop: verdicts, stress tests and the spec comparison.

pa-workshop (bash) collects what needs a time limit or root (SMART, fwupd, the kernel log,
Windows' event log) into a folder, then calls this program, which reads that folder and
/sys and prints a Markdown report. The stress tests run here too, because they need a
watchdog: a time limit and a temperature limit that stop the load.

    workshop.py health DIR                 the health check report
    workshop.py specs DIR [--expect FILE]  the inventory next to what the machine should have
    workshop.py stress PART [options]      one stress test (cpu, memory, gpu, disk)
    workshop.py evtx FILE [DAYS]           a summary of a Windows event log, as JSON

Everything here reads. The only programs it starts are stress-ng, memtester, vkmark, fio
with --readonly and badblocks in its read-only mode. Python standard library only, except
python3-evtx for Windows' event log.

PA_SYS and PA_PROC point it at another /sys and /proc, for the tests.
"""

import argparse
import datetime
import glob
import json
import os
import re
import signal
import subprocess
import sys
import time

SYS = os.environ.get("PA_SYS", "/sys")
PROC = os.environ.get("PA_PROC", "/proc")

GOOD, WATCH, REPLACE, UNKNOWN = "good", "watch", "replace", "not checked"
RANK = {UNKNOWN: 0, GOOD: 1, WATCH: 2, REPLACE: 3}
LABEL = {GOOD: "Good", WATCH: "Watch", REPLACE: "Replace", UNKNOWN: "Not checked"}


# --- Small helpers ------------------------------------------------------------------------


def read(path, default=""):
	try:
		with open(path, encoding="utf-8", errors="replace") as f:
			return f.read()
	except OSError:
		return default


def value(path):
	return read(path).strip()


def integer(path):
	try:
		return int(value(path))
	except ValueError:
		return None


def load(path):
	try:
		with open(path, encoding="utf-8", errors="replace") as f:
			return json.load(f)
	except (OSError, ValueError):
		return None


def is_int(v):
	return isinstance(v, int) and not isinstance(v, bool)


def clean(v):
	if v is None or v is False:
		return ""
	return " ".join(str(v).split())


def table(rows):
	"""Rows of cells, the first the header, as a Markdown table."""
	rows = [[clean(c).replace("|", "/") or "-" for c in row] for row in rows]
	widths = [max(3, max(len(row[i]) for row in rows)) for i in range(len(rows[0]))]
	out = []
	for n, row in enumerate(rows):
		out.append("| " + " | ".join(c.ljust(w) for c, w in zip(row, widths)) + " |")
		if n == 0:
			out.append("| " + " | ".join("-" * w for w in widths) + " |")
	return "\n".join(out)


def worst(verdicts):
	verdicts = list(verdicts)
	return max(verdicts, key=lambda v: RANK[v]) if verdicts else UNKNOWN


class Part:
	"""One line of the verdict table: a part, its verdict, why, and details for below."""

	def __init__(self, name):
		self.name = name
		self.findings = []  # (verdict, reason)
		self.details = []  # Markdown lines

	def add(self, verdict, reason):
		self.findings.append((verdict, reason))

	@property
	def verdict(self):
		return worst(v for v, _ in self.findings)

	def reason(self):
		top = self.verdict
		reasons = [r for v, r in self.findings if v == top]
		return "; ".join(reasons) if reasons else "nothing to check"


def verdict_report(parts):
	rows = [["Part", "Verdict", "Why"]]
	for p in parts:
		rows.append([p.name, LABEL[p.verdict], p.reason()])
	out = [table(rows), ""]
	for p in parts:
		out.append("### %s: %s" % (p.name, LABEL[p.verdict]))
		out.append("")
		others = [(v, r) for v, r in p.findings]
		for v, r in others:
			out.append("- %s: %s" % (LABEL[v], r))
		if others and p.details:
			out.append("")
		out.extend(p.details)
		out.append("")
	return "\n".join(out)


# --- Sensors ------------------------------------------------------------------------------

CPU_HWMON = ("coretemp", "k10temp", "zenpower", "cpu_thermal")
GPU_HWMON = ("amdgpu", "radeon", "nouveau")


def hwmons():
	"""Every hwmon device: (dir, name, real path of its device or "")."""
	out = []
	for d in sorted(glob.glob(os.path.join(SYS, "class/hwmon/hwmon*"))):
		dev = os.path.join(d, "device")
		out.append((d, value(os.path.join(d, "name")), os.path.realpath(dev) if os.path.exists(dev) else ""))
	return out


def temps(d):
	"""The temperature inputs of one hwmon dir: [(path, label, crit °C or None)]."""
	out = []
	for path in sorted(glob.glob(os.path.join(d, "temp*_input"))):
		base = path[: -len("_input")]
		label = value(base + "_label") or os.path.basename(base)
		crit = None
		for key in ("_crit", "_max"):
			milli = integer(base + key)
			if milli and 20000 < milli < 150000:
				crit = milli / 1000
				break
		out.append((path, label, crit))
	return out


def cpu_sensors():
	out = []
	for d, name, _ in hwmons():
		if name not in CPU_HWMON:
			continue
		for path, label, crit in temps(d):
			# k10temp: Tctl is what the CPU regulates on; Tccd are per die. coretemp: Package and Cores.
			out.append((path, "%s %s" % (name, label), crit))
	if not out:
		for zone in sorted(glob.glob(os.path.join(SYS, "class/thermal/thermal_zone*"))):
			if value(os.path.join(zone, "type")) in ("x86_pkg_temp", "cpu-thermal", "acpitz"):
				out.append((os.path.join(zone, "temp"), value(os.path.join(zone, "type")), None))
	return out


def gpu_sensors(slot=None):
	out = []
	for d, name, dev in hwmons():
		if name not in GPU_HWMON:
			continue
		if slot and os.path.basename(dev) != slot:
			continue
		for path, label, crit in temps(d):
			# amdgpu's junction and memory run hotter by design; the edge sensor is the one to limit on.
			if name == "amdgpu" and label in ("junction", "mem"):
				continue
			out.append((path, "%s %s" % (name, label), crit))
	return out


def disk_sensors(disk):
	"""The hwmon temperature of a disk: nvme's own, or drivetemp's for SATA."""
	dev = os.path.join(SYS, "block", disk, "device")
	if not os.path.exists(dev):
		return []
	real = os.path.realpath(dev)
	out = []
	for d, name, hdev in hwmons():
		if name in ("nvme", "drivetemp") and hdev and (hdev == real or real.startswith(hdev + "/") or hdev.startswith(real + "/")):
			for path, label, crit in temps(d):
				out.append((path, "%s %s" % (disk, label), crit))
				break  # the first (Composite for NVMe) is the drive's own
	return out


def read_temp(path):
	milli = integer(path)
	if milli is None:
		return None
	return milli / 1000


def hottest(sensors):
	values = [t for t in (read_temp(p) for p, _, _ in sensors) if t is not None and -40 < t < 150]
	return max(values) if values else None


def cpu_mhz():
	values = [integer(p) for p in glob.glob(os.path.join(SYS, "devices/system/cpu/cpu[0-9]*/cpufreq/scaling_cur_freq"))]
	values = [v for v in values if v]
	return sum(values) / len(values) / 1000 if values else None


def cpu_max_mhz():
	values = [integer(p) for p in glob.glob(os.path.join(SYS, "devices/system/cpu/cpu[0-9]*/cpufreq/cpuinfo_max_freq"))]
	values = [v for v in values if v]
	return max(values) / 1000 if values else None


def throttle_count():
	"""Intel's thermal throttle counters, summed; None where the CPU has none (AMD)."""
	paths = glob.glob(os.path.join(SYS, "devices/system/cpu/cpu[0-9]*/thermal_throttle/*_throttle_count"))
	if not paths:
		return None
	return sum(integer(p) or 0 for p in paths)


# --- Health check -------------------------------------------------------------------------

NVME_WARNINGS = (
	(0x01, REPLACE, "spare capacity is below its threshold"),
	(0x02, WATCH, "its temperature is outside its limits"),
	(0x04, REPLACE, "its reliability is degraded"),
	(0x08, REPLACE, "it has put itself in read-only mode"),
	(0x10, WATCH, "its volatile memory backup failed"),
)


def disk_verdict(part, data, rc, limit):
	"""SMART of one disk into findings on part. data is smartctl's JSON, rc what the run gave."""
	if rc == "124":
		part.add(REPLACE, "SMART did not answer within %s s: the disk may be failing; copy the data off first" % limit)
		return
	if not isinstance(data, dict) or not isinstance(data.get("smartctl"), dict):
		part.add(UNKNOWN, "SMART could not be read")
		return
	status = data["smartctl"].get("exit_status")
	status = status if is_int(status) else 0
	passed = (data.get("smart_status") or {}).get("passed")
	if passed is False:
		part.add(REPLACE, "SMART says the disk is failing")
	elif passed is None:
		part.add(UNKNOWN, "the disk gives no SMART health (common behind USB adapters)")
	hours = (data.get("power_on_time") or {}).get("hours")
	if is_int(hours):
		part.details.append("- Power-on hours: {:,}".format(hours))
	nvme = data.get("nvme_smart_health_information_log")
	if isinstance(nvme, dict):
		used = nvme.get("percentage_used")
		if is_int(used):
			part.details.append("- Endurance used: %d%%" % used)
			if used >= 100:
				part.add(REPLACE, "its rated endurance is used up (%d%%)" % used)
			elif used >= 80:
				part.add(WATCH, "%d%% of its rated endurance is used" % used)
		errors = nvme.get("media_errors")
		if is_int(errors):
			part.details.append("- Media errors: {:,}".format(errors))
			if errors > 0:
				part.add(WATCH, "{:,} media errors (data it could not read back)".format(errors))
		warning = nvme.get("critical_warning")
		if is_int(warning):
			for bit, verdict, text in NVME_WARNINGS:
				if warning & bit:
					part.add(verdict, "critical warning: " + text)
		spare, threshold = nvme.get("available_spare"), nvme.get("available_spare_threshold")
		if is_int(spare):
			part.details.append("- Available spare: %d%%" % spare + (" (threshold %d%%)" % threshold if is_int(threshold) else ""))
		unsafe = nvme.get("unsafe_shutdowns")
		if is_int(unsafe):
			part.details.append("- Unsafe shutdowns: {:,}".format(unsafe))
	attributes = {}
	for attribute in (data.get("ata_smart_attributes") or {}).get("table") or []:
		if isinstance(attribute, dict):
			attributes[attribute.get("id")] = attribute

	def raw(key):
		r = ((attributes.get(key) or {}).get("raw") or {}).get("value")
		return r if is_int(r) else None

	realloc, pending, offline, crc = raw(5), raw(197), raw(198), raw(199)
	for label, n in (("Reallocated sectors", realloc), ("Pending sectors", pending), ("Offline uncorrectable", offline), ("Interface CRC errors", crc)):
		if n is not None:
			part.details.append("- %s: {:,}".format(n) % label)
	if pending:
		part.add(REPLACE, "{:,} pending sectors: parts of the disk cannot be read".format(pending))
	if offline:
		part.add(REPLACE, "{:,} offline uncorrectable sectors".format(offline))
	if realloc:
		part.add(REPLACE if realloc >= 100 else WATCH, "{:,} reallocated sectors".format(realloc))
	if crc:
		part.add(WATCH, "{:,} interface CRC errors: check or replace the SATA cable".format(crc))
	logged = ((data.get("ata_smart_error_log") or {}).get("summary") or {}).get("count")
	if is_int(logged) and logged > 0:
		part.details.append("- Errors in the disk's own log: {:,}".format(logged))
		part.add(WATCH, "{:,} errors in the disk's own error log".format(logged))
	defects = data.get("scsi_grown_defect_list")
	if is_int(defects) and defects > 0:
		part.add(REPLACE if defects >= 100 else WATCH, "{:,} grown defects".format(defects))
	temperature = (data.get("temperature") or {}).get("current")
	if is_int(temperature):
		part.details.append("- Temperature now: %d C" % temperature)
		hdd = is_int(data.get("rotation_rate")) and data.get("rotation_rate") > 0
		if temperature >= (55 if hdd else 70):
			part.add(WATCH, "%d C at rest is hot for %s" % (temperature, "a hard disk" if hdd else "an SSD"))
	# smartctl's exit status bits, see man smartctl.
	if status & 8:
		part.add(REPLACE, "smartctl: the disk is failing")
	if status & 16:
		part.add(REPLACE, "an attribute is at or below its failure threshold")
	elif status & 32:
		part.add(WATCH, "an attribute was at or below its failure threshold in the past")
	if status & 128:
		part.add(WATCH, "its self-test log shows a failed test")
	if not part.findings or all(v == GOOD for v, _ in part.findings):
		part.add(GOOD, "SMART health passed, no errors or wear that matter")


def disks_parts(tmp, limit):
	parts = []
	guard = {}
	for line in read(os.path.join(tmp, "guard.txt")).splitlines():
		fields = line.split()
		if len(fields) >= 2 and fields[0].startswith("/dev/"):
			guard[fields[0]] = "the stick" if fields[1] == "the" else fields[1]
	for rcfile in sorted(glob.glob(os.path.join(tmp, "smart", "*.rc"))):
		name = os.path.basename(rcfile)[:-3]
		rc = read(rcfile).strip()
		if rc == "stick":
			continue
		data = load(os.path.join(tmp, "smart", name + ".json"))
		smart = data if isinstance(data, dict) else {}
		model = clean(smart.get("model_name")) or value(os.path.join(SYS, "block", name, "device/model"))
		serial = clean(smart.get("serial_number"))
		part = Part("Disk /dev/%s%s" % (name, ", " + model if model else ""))
		if serial:
			part.details.append("- Serial: " + serial)
		state = guard.get("/dev/" + name)
		if state:
			part.details.append("- Disk guard: " + state)
		if rc == "empty":
			part.add(UNKNOWN, "no medium")
		elif data is None and rc != "124":
			error = [line for line in read(os.path.join(tmp, "smart", name + ".json.err")).splitlines() if line.strip()]
			part.add(UNKNOWN, "SMART could not be read" + (": " + clean(error[0]) if error else ""))
		else:
			disk_verdict(part, data, rc, limit)
		parts.append(part)
	return parts


def memory_part(kernel):
	part = Part("Memory")
	mcs = sorted(glob.glob(os.path.join(SYS, "devices/system/edac/mc/mc[0-9]*")))
	if mcs:
		ce = sum(integer(os.path.join(m, "ce_count")) or 0 for m in mcs)
		ue = sum(integer(os.path.join(m, "ue_count")) or 0 for m in mcs)
		part.details.append("- ECC error reporting (EDAC): %d controller(s), %d corrected, %d uncorrected errors since boot" % (len(mcs), ce, ue))
		if ue:
			part.add(REPLACE, "%d uncorrected memory errors since boot (EDAC)" % ue)
		if ce:
			part.add(WATCH, "%d corrected memory errors since boot (EDAC): a module is getting weak" % ce)
		if not ce and not ue:
			part.add(GOOD, "no ECC errors since boot (EDAC)")
	else:
		part.add(UNKNOWN, "no ECC error reporting on this machine (normal without ECC memory); run the memory stress test")
	n = kernel.get("memory", 0)
	if n:
		part.add(WATCH, "%d memory or machine check errors in the kernel log since boot" % n)
	return part


def cooling_part():
	part = Part("Cooling (temperatures at rest)")
	rows = [["Sensor", "Now", "Limit"]]
	cpu_hot = None
	for d, name, _ in hwmons():
		for path, label, crit in temps(d):
			t = read_temp(path)
			if t is None or not -40 < t < 150:
				continue
			rows.append(["%s %s" % (name, label), "%.0f C" % t, "%.0f C" % crit if crit else "-"])
			if name in CPU_HWMON:
				cpu_hot = t if cpu_hot is None else max(cpu_hot, t)
			if crit and t >= crit - 5:
				part.add(REPLACE, "%s %s is at %.0f C at rest, close to its limit of %.0f C" % (name, label, t, crit))
	fans = []
	for path in sorted(glob.glob(os.path.join(SYS, "class/hwmon/hwmon*/fan*_input"))):
		rpm = integer(path)
		if rpm is not None:
			d = os.path.dirname(path)
			label = value(path[: -len("_input")] + "_label") or os.path.basename(path)[: -len("_input")]
			fans.append("%s %s: %d rpm" % (value(os.path.join(d, "name")), label, rpm))
	if cpu_hot is None:
		cpu_hot = hottest(cpu_sensors())
	if cpu_hot is not None:
		if cpu_hot >= 80:
			part.add(REPLACE, "the CPU is at %.0f C at rest: the cooler does not do its work (dust, fan, thermal paste)" % cpu_hot)
		elif cpu_hot >= 65:
			part.add(WATCH, "the CPU is at %.0f C at rest: warm; check for dust and the fan" % cpu_hot)
		else:
			part.add(GOOD, "the CPU is at %.0f C at rest" % cpu_hot)
	if len(rows) > 1:
		part.details.append(table(rows))
	else:
		part.add(UNKNOWN, "no temperature sensors found")
	if fans:
		part.details.append("")
		part.details.append("Fans: " + "; ".join(fans) + ". 0 rpm can be normal: many fans stop when cool.")
	return part


def battery_part():
	part = Part("Battery")
	found = False
	for sup in sorted(glob.glob(os.path.join(SYS, "class/power_supply/*"))):
		info = {}
		for line in read(os.path.join(sup, "uevent")).splitlines():
			key, _, val = line.partition("=")
			info[key.replace("POWER_SUPPLY_", "")] = val
		if info.get("TYPE") != "Battery" or info.get("SCOPE") == "Device":
			continue
		found = True
		name = os.path.basename(sup)
		full, design = info.get("ENERGY_FULL"), info.get("ENERGY_FULL_DESIGN")
		if not (full and design):
			full, design = info.get("CHARGE_FULL"), info.get("CHARGE_FULL_DESIGN")
		try:
			health = round(int(full) * 100 / int(design))
		except (TypeError, ValueError, ZeroDivisionError):
			part.add(UNKNOWN, "%s does not report its capacity" % name)
			continue
		wear = max(0, 100 - health)
		cycles = info.get("CYCLE_COUNT")
		part.details.append("- %s: holds %d%% of its design capacity%s, %s" % (
			name, min(health, 100), ", %s cycles" % cycles if cycles and cycles != "0" else "", info.get("STATUS", "status unknown").lower()))
		if wear >= 40:
			part.add(REPLACE, "%s holds only %d%% of its design capacity" % (name, health))
		elif wear >= 20:
			part.add(WATCH, "%s holds %d%% of its design capacity" % (name, health))
		else:
			part.add(GOOD, "%s holds %d%% of its design capacity" % (name, min(health, 100)))
	if not found:
		part.add(UNKNOWN, "no battery (normal for a desktop)")
	return part


def firmware_part(tmp):
	part = Part("Firmware updates")
	rc = read(os.path.join(tmp, "fwupd.rc")).strip()
	if rc == "skipped":
		part.add(UNKNOWN, "skipped (--offline)")
		return part
	data = load(os.path.join(tmp, "fwupd.json"))
	if rc == "124":
		part.add(UNKNOWN, "fwupd did not answer in time")
		return part
	if not isinstance(data, dict):
		error = [line for line in read(os.path.join(tmp, "fwupd.json.err")).splitlines() if line.strip()]
		if rc == "2" or any("No updates" in line or "No updatable" in line for line in error):
			part.add(GOOD, "fwupd knows no newer firmware for this machine's parts")
		else:
			part.add(UNKNOWN, "fwupd could not check" + (": " + clean(error[-1]) if error else "") + " (it needs the network)")
		return part
	updates = []
	for device in data.get("Devices") or []:
		releases = device.get("Releases") or []
		if not releases:
			continue
		newest = releases[0]
		updates.append("%s: %s -> %s%s" % (
			clean(device.get("Name")) or "a device", clean(device.get("Version")) or "?", clean(newest.get("Version")) or "?",
			" (%s)" % clean(newest.get("Summary")) if newest.get("Summary") else ""))
	if updates:
		part.add(WATCH, "%d firmware update(s) available from the maker (LVFS)" % len(updates))
		part.details.extend("- " + u for u in updates)
		part.details.append("")
		part.details.append("pocketagent installs nothing. Update from the maker's tool or `fwupdmgr update` on the installed system.")
	else:
		part.add(GOOD, "fwupd knows no newer firmware for this machine's parts")
	return part


# Lines of the kernel log since boot that point at hardware. (category, pattern)
KERNEL_PATTERNS = (
	("memory", re.compile(r"\b(EDAC|mce:|Machine check|Hardware Error)", re.I)),
	("pcie", re.compile(r"(PCIe Bus Error|AER: .*error)", re.I)),
	("disk", re.compile(r"(I/O error, dev (\w+)|Medium Error|UNC\b|failed command: READ|nvme\d+: (I/O|controller is down|Device not ready))", re.I)),
	("gpu", re.compile(r"(amdgpu.*(ring .* timeout|GPU reset)|nouveau.*(fifo|fault|timeout)|i915.*GPU HANG|Xe.*GPU hang)", re.I)),
	("thermal", re.compile(r"(temperature above threshold|cpu clock throttled|critical temperature)", re.I)),
)


def kernel_summary(text):
	"""Counts per category, and the first few lines of each, from `journalctl -k`."""
	counts, samples, disks = {}, {}, {}
	for line in text.splitlines():
		for category, pattern in KERNEL_PATTERNS:
			m = pattern.search(line)
			if not m:
				continue
			counts[category] = counts.get(category, 0) + 1
			samples.setdefault(category, [])
			if len(samples[category]) < 3:
				samples[category].append(line.strip()[:200])
			if category == "disk":
				dev = re.search(r"dev (\w+?)(\d*),|\b(nvme\d+)n?\d*", line)
				if dev:
					name = dev.group(1) or dev.group(3)
					disks[name] = disks.get(name, 0) + 1
			break
	return counts, samples, disks


def kernel_part(counts, samples):
	part = Part("Kernel log (this boot)")
	names = {"memory": "memory or machine check", "pcie": "PCIe bus", "disk": "disk I/O", "gpu": "graphics", "thermal": "overheating"}
	for category, n in sorted(counts.items()):
		part.add(WATCH, "%d %s error line(s)" % (n, names[category]))
		part.details.append("%s:" % names[category].capitalize())
		part.details.extend("    " + s for s in samples.get(category, []))
	if not counts:
		part.add(GOOD, "no hardware errors since boot")
	return part


# Windows' System log: (provider, event IDs or None for all, category).
WINDOWS_EVENTS = (
	("disk", {7, 11, 15, 51, 52, 153, 154}, "disk"),
	("Ntfs", {55, 98, 137, 140}, "file system"),
	("storahci", {129}, "disk"),
	("stornvme", {11, 129}, "disk"),
	("iaStorA", {129}, "disk"),
	("WHEA-Logger", None, "hardware (WHEA)"),
	("Kernel-Power", {41}, "unexpected shutdown"),
	("BugCheck", {1001}, "blue screen"),
	("Display", {4101}, "graphics driver"),
	("nvlddmkm", None, "graphics driver"),
	("amdkmdag", None, "graphics driver"),
)


def evtx_summary(path, days):
	"""Count the System log's hardware events of the last DAYS days."""
	import warnings

	warnings.simplefilter("ignore")
	from Evtx.Evtx import Evtx  # python3-evtx

	since = datetime.datetime.now() - datetime.timedelta(days=days)
	found = {}
	provider_re = re.compile(r'<Provider Name="([^"]*)"')
	id_re = re.compile(r"<EventID[^>]*>(\d+)</EventID>")
	level_re = re.compile(r"<Level>(\d+)</Level>")
	with Evtx(path) as log:
		for record in log.records():
			try:
				when = record.timestamp()
			except Exception:  # a damaged record: skip it
				continue
			if when < since:
				continue
			try:
				xml = record.xml()
			except Exception:
				continue
			provider = provider_re.search(xml)
			event = id_re.search(xml)
			if not provider or not event:
				continue
			name = provider.group(1).replace("Microsoft-Windows-", "")
			number = int(event.group(1))
			level = level_re.search(xml)
			level = int(level.group(1)) if level else 4
			for want, ids, category in WINDOWS_EVENTS:
				if name != want or (ids is not None and number not in ids):
					continue
				if ids is None and level > 3:
					continue  # whole providers: only warnings and worse
				key = "%s %s %d" % (category, name, number)
				entry = found.setdefault(key, {"category": category, "provider": name, "id": number, "count": 0, "last": ""})
				entry["count"] += 1
				stamp = when.strftime("%Y-%m-%d")
				if stamp > entry["last"]:
					entry["last"] = stamp
	return {"days": days, "events": sorted(found.values(), key=lambda e: -e["count"])}


def windows_part(tmp):
	part = Part("Windows event log")
	notes = read(os.path.join(tmp, "windows", "notes")).splitlines()
	summaries = sorted(glob.glob(os.path.join(tmp, "windows", "*.json")))
	for note in notes:
		part.details.append("- " + note)
	if not summaries:
		part.add(UNKNOWN, "no readable Windows installation found" + (" (see below)" if notes else ""))
		return part
	for path in summaries:
		where = os.path.basename(path)[:-5].replace("_", "/")
		data = load(path)
		if not isinstance(data, dict):
			error = read(path[:-5] + ".err").strip().splitlines()
			part.add(UNKNOWN, "the log on %s could not be read%s" % (where, ": " + error[-1] if error else ""))
			continue
		events = data.get("events") or []
		days = data.get("days", 30)
		if not events:
			part.add(GOOD, "no hardware events in the last %d days (System log on %s)" % (days, where))
			continue
		rows = [["What", "Source and event", "Count", "Last"]]
		for e in events:
			rows.append([e["category"], "%s %d" % (e["provider"], e["id"]), str(e["count"]), e["last"]])
			cat, n = e["category"], e["count"]
			if cat == "disk":
				part.add(REPLACE if e["id"] in (7, 51) and n >= 5 else WATCH, "%d disk errors (%s %d)" % (n, e["provider"], e["id"]))
			elif cat == "hardware (WHEA)":
				part.add(WATCH, "%d hardware error reports (WHEA %d): CPU, memory or PCIe" % (n, e["id"]))
			elif cat in ("unexpected shutdown", "blue screen"):
				part.add(WATCH if n >= 3 else GOOD, "%d %s(s)" % (n, cat))
			else:
				part.add(WATCH if n >= 3 else GOOD, "%d %s event(s) (%s %d)" % (n, cat, e["provider"], e["id"]))
		part.details.append("")
		part.details.append("System log on %s, last %d days:" % (where, days))
		part.details.append("")
		part.details.append(table(rows))
	return part


def health(tmp, limit):
	kernel = kernel_summary(read(os.path.join(tmp, "kernel.log")))
	counts, samples, disk_errors = kernel
	disks = disks_parts(tmp, limit)
	for part in disks:
		name = part.name.split()[1].replace("/dev/", "")
		for dev, n in disk_errors.items():
			if name == dev or name.startswith(dev):
				part.add(WATCH, "%d I/O error line(s) in the kernel log since boot" % n)
	parts = disks + [memory_part(counts), cooling_part(), battery_part(), firmware_part(tmp), kernel_part(counts, samples), windows_part(tmp)]
	return parts


def cmd_health(args):
	parts = health(args.dir, args.smart_timeout)
	print(verdict_report(parts))
	return 0


# --- Spec comparison ----------------------------------------------------------------------

SPEED_RE = re.compile(r"([\d.]+)\s*GT/s")


def gts(text):
	m = SPEED_RE.search(text or "")
	return float(m.group(1)) if m else None


def pcie_links():
	"""PCIe links: (slot, class, now speed, now width, possible speed, possible width).

	Possible is the lower of what the device and the port above it can do."""
	out = []
	for dev in sorted(glob.glob(os.path.join(SYS, "bus/pci/devices/*"))):
		cur_s, max_s = gts(value(os.path.join(dev, "current_link_speed"))), gts(value(os.path.join(dev, "max_link_speed")))
		cur_w, max_w = integer(os.path.join(dev, "current_link_width")), integer(os.path.join(dev, "max_link_width"))
		if not (cur_s and max_s and cur_w and max_w):
			continue
		cls = value(os.path.join(dev, "class"))
		if cls.startswith("0x0604"):
			continue  # bridges and ports themselves
		parent = os.path.dirname(os.path.realpath(dev))
		p_s, p_w = gts(value(os.path.join(parent, "max_link_speed"))), integer(os.path.join(parent, "max_link_width"))
		if p_s:
			max_s = min(max_s, p_s)
		if p_w:
			max_w = min(max_w, p_w)
		out.append((os.path.basename(dev), cls, cur_s, cur_w, max_s, max_w))
	return out


PCIE_GEN = {2.5: "1", 5.0: "2", 8.0: "3", 16.0: "4", 32.0: "5", 64.0: "6"}


def gen(speed):
	return "Gen%s" % PCIE_GEN.get(speed, "?")


def pci_names(tmp):
	names = {}
	for line in read(os.path.join(tmp, "lspci.txt")).splitlines():
		slot, _, rest = line.partition(" ")
		if slot:
			names[slot if slot.count(":") == 2 else "0000:" + slot] = rest.strip()
	return names


def parse_dmi(text, kind):
	"""Blocks of `dmidecode --type N`: a list of dicts."""
	out = []
	for block in text.split("\n\n"):
		if "DMI type %d," % kind not in block:
			continue
		fields = {}
		for line in block.splitlines():
			line = line.strip()
			if ":" in line:
				key, _, val = line.partition(":")
				fields[key.strip()] = val.strip()
		out.append(fields)
	return out


def mts(text):
	m = re.match(r"(\d+)\s*(MT/s|MHz)", text or "")
	return int(m.group(1)) if m else None


def size_mb(text):
	m = re.match(r"(\d+)\s*(TB|GB|MB|kB)", text or "")
	if not m:
		return 0
	return int(m.group(1)) * {"TB": 1048576, "GB": 1024, "MB": 1, "kB": 1 / 1024}[m.group(2)]


def memory_facts(tmp):
	modules = []
	for m in parse_dmi(read(os.path.join(tmp, "dmi17.txt")), 17):
		mb = size_mb(m.get("Size", ""))
		modules.append({
			"slot": m.get("Locator", "?"), "mb": mb, "type": m.get("Type", ""),
			"rated": mts(m.get("Speed")), "running": mts(m.get("Configured Memory Speed") or m.get("Configured Clock Speed")),
			"part": m.get("Part Number", ""), "maker": m.get("Manufacturer", ""),
		})
	arrays = parse_dmi(read(os.path.join(tmp, "dmi16.txt")), 16)
	max_mb = sum(size_mb(a.get("Maximum Capacity", "")) for a in arrays if a.get("Use") in (None, "System Memory"))
	ecc = ", ".join(sorted({a.get("Error Correction Type", "") for a in arrays if a.get("Error Correction Type")}))
	kb = 0
	for line in read(os.path.join(PROC, "meminfo")).splitlines():
		if line.startswith("MemTotal:"):
			kb = int(line.split()[1])
	return modules, max_mb, ecc, kb


def gb(mb):
	v = mb / 1024
	return ("%d GB" % v) if abs(v - round(v)) < 0.05 else ("%.1f GB" % v)


def cpu_model():
	for line in read(os.path.join(PROC, "cpuinfo")).splitlines():
		if line.startswith("model name"):
			return line.partition(":")[2].strip()
	return ""


def sata_links(tmp):
	"""SATA disks whose link runs slower than both ends can: from smartctl's interface_speed."""
	out = []
	for path in sorted(glob.glob(os.path.join(tmp, "smart", "*.json"))):
		data = load(path)
		if not isinstance(data, dict):
			continue
		speed = data.get("interface_speed") or {}
		top = (speed.get("max") or {}).get("units_per_second")
		now = (speed.get("current") or {}).get("units_per_second")
		unit = (speed.get("max") or {}).get("bits_per_unit")
		if is_int(top) and is_int(now) and is_int(unit):
			out.append((os.path.basename(path)[:-5], clean(data.get("model_name")), now * unit / 1e9, top * unit / 1e9))
	return out


def read_expect(path):
	"""key: value lines; # comments. Keys may repeat (disk, gpu)."""
	out = {}
	for line in read(path).splitlines():
		line = line.split("#", 1)[0].strip()
		if not line or ":" not in line:
			continue
		key, _, val = line.partition(":")
		out.setdefault(key.strip().lower(), []).append(val.strip())
	return out


def norm(s):
	return re.sub(r"[^a-z0-9]+", " ", (s or "").lower()).strip()


def contains(haystack, needle):
	return norm(needle) in norm(haystack)


EXPECT_TEMPLATE = """\
# What the machine should have, from the maker's spec sheet. Lines are "key: value".
# Text values match when they appear in what the machine reports (case and punctuation ignored).
cpu: Core i5-8350U
memory_gb: 16
memory_type: DDR4
memory_speed: 2400        # MT/s, the lowest the machine should run at
memory_modules: 2
gpu: UHD Graphics 620     # may repeat
disk: 512                 # model or size in GB; may repeat
wifi: Wireless-AC 8265
"""


def specs(tmp, expect):
	parts = []
	names = pci_names(tmp)

	# PCIe
	part = Part("PCIe links")
	rows = [["Device", "Runs at", "Can run at"]]
	for slot, cls, cur_s, cur_w, max_s, max_w in pcie_links():
		name = names.get(slot, slot)
		rows.append([name[:60], "%s x%d" % (gen(cur_s), cur_w), "%s x%d" % (gen(max_s), max_w)])
		if cur_w < max_w:
			part.add(WATCH, "%s runs on %d of %d lanes: a slot with fewer lanes, dirt on the contacts, or a shared slot" % (name[:60], cur_w, max_w))
		if cur_s < max_s:
			if cls.startswith("0x03"):
				part.details.append("- %s runs at %s now; graphics cards slow the link down at rest. Check it again during `pa-workshop stress gpu`." % (name[:60], gen(cur_s)))
			else:
				part.add(WATCH, "%s runs at %s while both ends can do %s" % (name[:60], gen(cur_s), gen(max_s)))
	if len(rows) > 1:
		part.details.insert(0, table(rows))
		part.details.insert(1, "")
		if not part.findings:
			part.add(GOOD, "every PCIe device runs at the width and speed it and its slot can do")
	else:
		part.add(UNKNOWN, "no PCIe link information found")
	parts.append(part)

	# SATA
	links = sata_links(tmp)
	if links:
		part = Part("SATA links")
		for disk, model, now, top in links:
			part.details.append("- /dev/%s %s: %.1f Gb/s of %.1f Gb/s" % (disk, model, now, top))
			if now + 0.01 < top:
				part.add(WATCH, "/dev/%s runs at %.1f Gb/s of %.1f: an old cable, a slower port or an old controller" % (disk, now, top))
		if not part.findings:
			part.add(GOOD, "every SATA disk runs at its top link speed")
		parts.append(part)

	# Memory
	modules, max_mb, ecc, kb = memory_facts(tmp)
	part = Part("Memory")
	fitted = [m for m in modules if m["mb"]]
	total = sum(m["mb"] for m in fitted)
	if modules:
		rows = [["Slot", "Size", "Type", "Rated", "Running at", "Part number"]]
		for m in modules:
			rows.append([m["slot"], gb(m["mb"]) if m["mb"] else "empty", m["type"] if m["mb"] else "",
				"%d MT/s" % m["rated"] if m["rated"] and m["mb"] else "", "%d MT/s" % m["running"] if m["running"] and m["mb"] else "", m["part"] if m["mb"] else ""])
		part.details.append(table(rows))
		part.details.append("")
		part.details.append("- Installed: %s in %d of %d slots%s" % (gb(total), len(fitted), len(modules), ", at most %s" % gb(max_mb) if max_mb else ""))
		if ecc:
			part.details.append("- Error correction: " + ecc)
		if kb:
			part.details.append("- Usable by Linux: %s" % gb(kb / 1024))
		if len(fitted) == 1 and len(modules) >= 2:
			part.add(WATCH, "one module in %d slots: the memory runs single channel (slower), or a module is missing" % len(modules))
		slow = [m for m in fitted if m["rated"] and m["running"] and m["running"] < m["rated"]]
		if slow:
			m = slow[0]
			part.add(GOOD, "runs at %d of the rated %d MT/s: normal without XMP/EXPO in the firmware or with a slower module beside it" % (m["running"], m["rated"]))
		sizes = {m["mb"] for m in fitted}
		if len(sizes) > 1:
			part.add(WATCH, "modules of different sizes: only part of the memory runs dual channel")
		if kb and total and kb / 1024 < total * 0.85 - 512:
			part.add(WATCH, "Linux sees %s of %s: the rest is reserved (graphics), or a module is not recognised" % (gb(kb / 1024), gb(total)))
		if not part.findings:
			part.add(GOOD, "%s in %d of %d slots, nothing odd" % (gb(total), len(fitted), len(modules)))
	else:
		part.add(UNKNOWN, "the firmware does not describe its memory modules")
	parts.append(part)

	# Against the spec sheet
	part = Part("Spec sheet")
	if expect is None:
		part.add(UNKNOWN, "no spec sheet given; see below")
		part.details.append("Copy the values from the maker's spec sheet into a file like this and run "
			"`sudo pa-workshop specs --expect FILE`:")
		part.details.append("")
		part.details.extend("    " + line for line in EXPECT_TEMPLATE.splitlines())
	else:
		cpu = cpu_model()
		gpus = [n for s, n in names.items() if re.search(r"VGA|3D|Display", n)]
		nets = [n for s, n in names.items() if re.search(r"Network|Ethernet|Wireless|Wi-Fi", n, re.I)]
		disk_names = [d for d in read(os.path.join(tmp, "disks.txt")).splitlines() if d.strip()]
		rows = [["What", "Spec sheet", "This machine", "Same?"]]

		def check(what, want, have, ok, verdict=WATCH):
			rows.append([what, want, have, "yes" if ok else "no"])
			if not ok:
				part.add(verdict, "%s: the sheet says %s, the machine has %s" % (what, want, have or "nothing"))

		for want in expect.get("cpu", []):
			check("CPU", want, cpu, contains(cpu, want))
		for want in expect.get("memory_gb", []):
			try:
				check("Memory", want + " GB", gb(total), abs(total / 1024 - float(want)) < 0.6)
			except ValueError:
				part.add(UNKNOWN, "memory_gb is not a number: " + want)
		for want in expect.get("memory_type", []):
			types = ", ".join(sorted({m["type"] for m in fitted})) or "not reported"
			check("Memory type", want, types, contains(types, want))
		for want in expect.get("memory_speed", []):
			running = min((m["running"] or m["rated"] or 0 for m in fitted), default=0)
			try:
				check("Memory speed", want + " MT/s", "%d MT/s" % running if running else "not reported", running >= int(want), GOOD if not running else WATCH)
			except ValueError:
				part.add(UNKNOWN, "memory_speed is not a number: " + want)
		for want in expect.get("memory_modules", []):
			check("Memory modules", want, str(len(fitted)), want.isdigit() and int(want) == len(fitted))
		for want in expect.get("gpu", []):
			match = [g for g in gpus if contains(g, want)]
			check("GPU", want, match[0] if match else "; ".join(gpus), bool(match))
		for want in expect.get("wifi", []):
			match = [n for n in nets if contains(n, want)]
			check("Wi-Fi", want, match[0] if match else "; ".join(nets), bool(match))
		for want in expect.get("disk", []):
			match = [d for d in disk_names if contains(d, want) or contains(d, want + " GB")]
			check("Disk", want, match[0] if match else "; ".join(disk_names), bool(match))
		if len(rows) > 1:
			part.details.append(table(rows))
		if not part.findings:
			part.add(GOOD, "the machine matches the spec sheet on every line given")
	parts.append(part)
	return parts


def cmd_specs(args):
	expect = read_expect(args.expect) if args.expect else None
	if args.expect and not os.path.isfile(args.expect):
		print("workshop.py: %s not found" % args.expect, file=sys.stderr)
		return 2
	print(verdict_report(specs(args.dir, expect)))
	return 0


# --- Stress tests -------------------------------------------------------------------------


def say(text):
	print("pa-workshop: " + text, file=sys.stderr, flush=True)


def undo_backspaces(text):
	"""memtester draws progress with backspaces; keep what is left on screen."""
	out = []
	for line in text.split("\n"):
		buf = []
		for ch in line:
			if ch == "\b":
				if buf:
					buf.pop()
			else:
				buf.append(ch)
		out.append("".join(buf))
	return "\n".join(out)


class Watch:
	"""Run a load with a time limit and a temperature limit; sample once a second."""

	def __init__(self, sensors, max_temp, seconds):
		self.sensors = sensors
		self.max_temp = max_temp
		self.seconds = seconds
		self.samples = []  # (seconds, temp, MHz)
		self.reason = ""
		self.peak = None

	def stop_group(self, proc):
		if proc.poll() is not None:
			return
		for sig, wait in ((signal.SIGTERM, 10), (signal.SIGKILL, 5)):
			try:
				os.killpg(proc.pid, sig)
			except ProcessLookupError:
				return
			try:
				proc.wait(wait)
				return
			except subprocess.TimeoutExpired:
				continue

	def run(self, cmd, out_path, label, seconds=None):
		"""Start cmd in its own process group, watch it, stop it. Returns its exit code or None."""
		seconds = self.seconds if seconds is None else seconds
		start = time.monotonic()
		base = self.samples[-1][0] + 1 if self.samples else 0  # a Watch can time several runs
		with open(out_path, "ab") as out:
			proc = subprocess.Popen(cmd, stdout=out, stderr=subprocess.STDOUT, stdin=subprocess.DEVNULL, start_new_session=True)
			next_say = 0
			try:
				while True:
					elapsed = time.monotonic() - start
					t = hottest(self.sensors)
					self.samples.append((base + elapsed, t, cpu_mhz()))
					if t is not None:
						self.peak = t if self.peak is None else max(self.peak, t)
					if proc.poll() is not None:
						self.reason = self.reason or "finished"
						break
					if t is not None and t >= self.max_temp:
						self.reason = "temperature limit: %.0f C reached the limit of %.0f C" % (t, self.max_temp)
						break
					if elapsed >= seconds:
						self.reason = "time limit of %d s reached" % seconds
						break
					if elapsed >= next_say:
						say("%s: %d of %d s%s" % (label, elapsed, seconds, ", %.0f C" % t if t is not None else ""))
						next_say += 15
					time.sleep(1)
			except KeyboardInterrupt:
				self.reason = "stopped by the person (Ctrl+C)"
			finally:
				self.stop_group(proc)
		return proc.returncode if self.reason == "finished" else None

	def peak_text(self):
		return "peak %.0f C" % self.peak if self.peak is not None else "no temperature read"

	def summary(self):
		temps = [t for _, t, _ in self.samples if t is not None]
		mhz = [m for _, _, m in self.samples if m]
		lines = ["- Stopped by: " + self.reason, "- Ran for: %d s" % (self.samples[-1][0] if self.samples else 0)]
		if temps:
			lines.append("- Temperature: %.0f C at the start, %.0f C at the peak (limit %.0f C)" % (temps[0], max(temps), self.max_temp))
		if mhz:
			lines.append("- Average clock under load: %.0f MHz" % (sum(mhz) / len(mhz)))
		return lines

	def minutes(self):
		"""One row per minute: highest temperature and average clock."""
		rows = [["Minute", "Peak temperature", "Average clock"]]
		buckets = {}
		for s, t, m in self.samples:
			buckets.setdefault(int(s // 60), []).append((t, m))
		for minute in sorted(buckets):
			ts = [t for t, _ in buckets[minute] if t is not None]
			ms = [m for _, m in buckets[minute] if m]
			rows.append([str(minute + 1), "%.0f C" % max(ts) if ts else "-", "%.0f MHz" % (sum(ms) / len(ms)) if ms else "-"])
		return table(rows) if len(rows) > 1 else ""


def need_sensors(sensors, what, args):
	if sensors:
		return True
	if args.allow_no_sensor:
		say("no temperature sensor for the %s: running with the time limit only (--allow-no-sensor)" % what)
		return True
	say("no temperature sensor found for the %s, so the temperature limit cannot work. "
		"Run it with --allow-no-sensor and a short --minutes to run it anyway." % what)
	return False


def tail(path, n=15):
	return [line.rstrip() for line in undo_backspaces(read(path)).splitlines() if line.strip()][-n:]


def stress_cpu(args, work):
	sensors = cpu_sensors()
	if not need_sensors(sensors, "CPU", args):
		return None
	part = Part("CPU and cooling")
	watch = Watch(sensors, args.max_temp or 90, int(args.minutes * 60))
	before = throttle_count()
	top = cpu_max_mhz()
	out = os.path.join(work, "stress-ng.log")
	# --verify checks every result: a CPU that computes wrong under heat fails here.
	# stress-ng ends itself at the time limit; the watch stops it 30 s later if it does not.
	cmd = ["stress-ng", "--cpu", "0", "--cpu-method", "all", "--verify", "--metrics-brief", "--timeout", "%ds" % watch.seconds]
	say("CPU: stress-ng on every core, at most %g min, stop at %.0f C" % (args.minutes, watch.max_temp))
	rc = watch.run(cmd, out, "CPU", seconds=watch.seconds + 30)
	after = throttle_count()
	failed = [int(n) for n in re.findall(r"\bfailed: (\d+)", read(out))]
	if rc == 2 or any(failed):
		part.add(REPLACE, "stress-ng found wrong results: the CPU (or its memory) computes wrong under load")
	elif rc not in (None, 0):
		part.add(WATCH, "stress-ng stopped with exit status %d; see the log below" % rc)
	if watch.reason.startswith("temperature"):
		part.add(WATCH, "it reached %.0f C and was stopped: the cooling cannot keep up (dust, fan, thermal paste)" % watch.peak)
	if before is not None and after is not None and after > before:
		part.add(WATCH, "the CPU throttled itself %d times for heat" % (after - before))
	mhz = [m for _, _, m in watch.samples[5:] if m]
	if top and mhz and sum(mhz) / len(mhz) < top * 0.5:
		part.add(WATCH, "under load it ran at %.0f MHz on average, less than half its top speed of %.0f MHz" % (sum(mhz) / len(mhz), top))
	if watch.reason.startswith("stopped"):
		part.add(UNKNOWN, "stopped early by the person")
	if not part.findings:
		part.add(GOOD, "ran its full time without errors, %s" % watch.peak_text())
	part.details += watch.summary()
	if top:
		part.details.append("- Top speed of this CPU: %.0f MHz" % top)
	if before is not None:
		part.details.append("- Thermal throttle events during the test: %d" % ((after or 0) - before))
	part.details += ["", watch.minutes(), "", "stress-ng's last lines:", ""] + ["    " + line for line in tail(out)]
	return part, "stress-ng --cpu 0 --cpu-method all --verify"


def stress_memory(args, work):
	sensors = cpu_sensors()
	if not need_sensors(sensors, "CPU", args):
		return None
	part = Part("Memory")
	avail = 0
	for line in read(os.path.join(PROC, "meminfo")).splitlines():
		if line.startswith("MemAvailable:"):
			avail = int(line.split()[1]) // 1024
	# Leave room for the live system: it runs from RAM.
	mb = args.megabytes or max(64, int(avail * 0.85) - 512)
	watch = Watch(sensors, args.max_temp or 90, int(args.minutes * 60))
	out = os.path.join(work, "memtester.log")
	say("memory: memtester on %d MB of %d MB free, at most %g min" % (mb, avail, args.minutes))
	rc = watch.run(["memtester", "%dM" % mb, "1"], out, "memory")
	text = undo_backspaces(read(out))
	tests = re.findall(r"^\s+([A-Za-z][A-Za-z ]+?)\s*:\s*(ok|FAILURE.*)$", text, re.M)
	failures = [line.strip() for line in text.splitlines() if "FAILURE" in line]
	if failures or (rc is not None and rc & 0x06):
		part.add(REPLACE, "memtester found errors: a memory module is faulty (%d failure lines)" % len(failures))
	elif rc is not None and rc & 0x01:
		part.add(UNKNOWN, "memtester could not reserve the memory; try a smaller --megabytes")
	elif rc == 0:
		part.add(GOOD, "a full pass over %d MB without errors" % mb)
	elif watch.reason.startswith("temperature"):
		part.add(WATCH, "stopped at the temperature limit after %d tests without errors" % len(tests))
	else:
		part.add(GOOD if tests else UNKNOWN, "%d tests passed before it was stopped (%s); no errors" % (len(tests), watch.reason))
	part.details += watch.summary()
	part.details.append("- Tested: %d MB of %d MB free. memtester only tests memory Linux is not using; "
		"memtest86+ from the boot menu tests all of it, where it boots with Secure Boot on." % (mb, avail))
	if tests:
		part.details += ["", table([["Test", "Result"]] + [[n, r] for n, r in tests])]
	if failures:
		part.details += ["", "Failures (first 10):", ""] + ["    " + f for f in failures[:10]]
	return part, "memtester %dM 1" % mb


def drm_card(slot):
	for card in sorted(glob.glob(os.path.join(SYS, "bus/pci/devices", slot, "drm/card*"))):
		return "/dev/dri/" + os.path.basename(card)
	return None


def gpus():
	out = []
	for dev in sorted(glob.glob(os.path.join(SYS, "bus/pci/devices/*"))):
		if value(os.path.join(dev, "class")).startswith("0x03"):
			out.append(os.path.basename(dev))
	return out


def stress_gpu(args, work):
	slots = [args.gpu] if args.gpu else gpus()
	if not slots:
		say("no graphics card found")
		return None
	slot = slots[-1] if not args.gpu else args.gpu  # the last is usually the add-in card
	card = drm_card(slot)
	if not card:
		say("%s has no display driver (no /dev/dri card), so Vulkan cannot use it" % slot)
		return None
	sensors = gpu_sensors(slot)
	if not need_sensors(sensors, "graphics card", args):
		return None
	part = Part("Graphics card %s" % slot)
	watch = Watch(sensors, args.max_temp or 90, int(args.minutes * 60))
	out = os.path.join(work, "vkmark.log")
	since = datetime.datetime.now().strftime("%Y-%m-%d %H:%M:%S")
	# vkmark draws on the screen itself through KMS: the screen shows the test until it ends.
	cmd = ["vkmark", "--winsys", "kms", "--winsys-options", "kms-drm-device=" + card, "--run-forever", "--fullscreen"]
	say("graphics: vkmark on %s (%s), at most %g min, stop at %.0f C. The screen shows the test until it ends." % (slot, card, args.minutes, watch.max_temp))
	rc = watch.run(cmd, out, "graphics")
	log = subprocess.run(["journalctl", "-k", "--since", since, "--no-pager", "-q"], capture_output=True, text=True, check=False).stdout
	counts, samples, _ = kernel_summary(log)
	if rc is not None:
		part.add(WATCH, "vkmark ended by itself after %d s (exit status %d): the driver or the card failed; see the log" % (watch.samples[-1][0], rc))
	if counts.get("gpu"):
		part.add(WATCH, "%d graphics errors in the kernel log during the test (hangs or resets)" % counts["gpu"])
	if watch.reason.startswith("temperature"):
		part.add(WATCH, "it reached %.0f C and was stopped: the card's cooling cannot keep up" % watch.peak)
	if watch.reason.startswith("stopped"):
		part.add(UNKNOWN, "stopped early by the person")
	if not part.findings:
		part.add(GOOD, "ran its full time without driver errors, %s" % watch.peak_text())
	links = [link for link in pcie_links() if link[0] == slot]
	part.details += watch.summary()
	for _, _, cur_s, cur_w, max_s, max_w in links:
		part.details.append("- PCIe link at the end of the test: %s x%d (can do %s x%d)" % (gen(cur_s), cur_w, gen(max_s), max_w))
	fps = re.findall(r"FPS:\s*(\d+)", read(out))
	if fps:
		part.details.append("- Frames per second: %s to %s over the scenes" % (min(fps, key=int), max(fps, key=int)))
	part.details += ["", watch.minutes(), "", "vkmark's last lines:", ""] + ["    " + line for line in tail(out)]
	for line in samples.get("gpu", []):
		part.details.append("    kernel: " + line)
	return part, " ".join(cmd)


def fio_read(disk, pattern, bs, depth, seconds, work):
	out = os.path.join(work, "fio-%s.json" % pattern)
	cmd = ["fio", "--readonly", "--name=" + pattern, "--filename=/dev/" + disk, "--rw=" + pattern, "--bs=" + bs,
		"--iodepth=%d" % depth, "--ioengine=libaio", "--direct=1", "--runtime=%d" % seconds, "--time_based",
		"--output-format=json", "--output=" + out]
	return cmd, out


def stress_disk(args, work):
	disk = os.path.basename(args.disk or "")
	if not disk or not os.path.exists(os.path.join(SYS, "block", disk)):
		say("name a whole disk: pa-workshop stress disk /dev/sda")
		return None
	if read(os.path.join(work, "stick")).strip() == "/dev/" + disk:
		say("/dev/%s is the pocketagent stick; test the machine's disks" % disk)
		return None
	smart = load(os.path.join(work, "smart.json")) or {}
	check = Part("check")
	if smart:
		disk_verdict(check, smart, read(os.path.join(work, "smart.rc")).strip(), 20)
	if check.verdict == REPLACE:
		say("/dev/%s looks like it is failing (%s). A long read test can finish it off: copy the data off first with ddrescue." % (disk, check.reason()))
		return None
	sectors = integer(os.path.join(SYS, "block", disk, "size")) or 0
	rota = value(os.path.join(SYS, "block", disk, "queue/rotational")) == "1"
	sensors = disk_sensors(disk)
	if not need_sensors(sensors, "disk", args):
		return None
	model = clean(smart.get("model_name")) or value(os.path.join(SYS, "block", disk, "device/model"))
	part = Part("Disk /dev/%s%s" % (disk, ", " + model if model else ""))
	watch = Watch(sensors, args.max_temp or (60 if rota else 75), int(args.minutes * 60))
	commands = []

	# Speed: sequential and random reads.
	results = {}
	for pattern, bs, depth in (("read", "1M", 8), ("randread", "4k", 32)):
		cmd, out = fio_read(disk, pattern, bs, depth, 30, work)
		commands.append(" ".join(cmd))
		say("disk: %s with fio --readonly, 30 s" % pattern)
		rc = watch.run(cmd, os.path.join(work, "fio.log"), "disk " + pattern, seconds=45)
		data = load(out) or {}
		job = (data.get("jobs") or [{}])[0].get("read") or {}
		if rc == 0 and job:
			results[pattern] = (job.get("bw_bytes", 0) / 1e6, job.get("iops", 0))
		else:
			part.add(WATCH, "fio %s did not finish (%s)" % (pattern, watch.reason if rc is None else "exit status %d" % rc))
		if watch.reason.startswith(("temperature", "stopped")):
			break
		watch.reason = ""
	if "read" in results:
		mbps = results["read"][0]
		part.details.append("- Sequential read: %.0f MB/s" % mbps)
		kind = "NVMe" if disk.startswith("nvme") else ("hard disk" if rota else "SATA SSD")
		low = {"NVMe": 800, "SATA SSD": 300, "hard disk": 80}[kind]
		if mbps < low:
			part.add(WATCH, "sequential read of %.0f MB/s is slow for a %s (expect more than %d); see the link speed in `pa-workshop specs`" % (mbps, kind, low))
	if "randread" in results:
		part.details.append("- Random 4k read: %.0f IOPS" % results["randread"][1])

	# Surface scan: badblocks in its read-only mode (no -w, no -n), in pieces, so the limits work.
	if args.surface and not watch.reason.startswith(("temperature", "stopped")):
		block = 4096
		blocks = sectors * 512 // block
		piece = 262144  # 1 GiB
		bad_out = os.path.join(work, "badblocks.txt")
		done, bad = 0, 0
		start = time.monotonic()
		budget = int(args.minutes * 60)
		say("disk: read-only surface scan of %.0f GB, at most %g min" % (blocks * block / 1e9, args.minutes))
		commands.append("badblocks -b 4096 -o FILE /dev/%s LAST FIRST (read-only mode, in 1 GiB pieces)" % disk)
		watch.reason = ""
		while done < blocks:
			left = budget - (time.monotonic() - start)
			if left <= 0:
				watch.reason = "time limit of %d s reached" % budget
				break
			last = min(blocks, done + piece) - 1
			cmd = ["badblocks", "-b", str(block), "-o", bad_out + ".part", "/dev/" + disk, str(last), str(done)]
			# One piece of 1 GiB takes seconds; a piece that takes minutes means the disk stalls.
			rc = watch.run(cmd, os.path.join(work, "badblocks.log"), "surface %d%%" % (done * 100 // blocks), seconds=min(left, 300))
			bad += len([line for line in read(bad_out + ".part").splitlines() if line.strip()])
			if rc is None:
				if watch.reason.startswith("time limit of 300"):
					watch.reason = "the disk stopped answering (a 1 GiB piece took more than 5 minutes)"
					part.add(REPLACE, "the disk stalled during the surface scan")
				break
			if rc != 0:
				watch.reason = "badblocks failed with exit status %d: %s" % (rc, "; ".join(tail(os.path.join(work, "badblocks.log"), 1)))
				part.add(WATCH, "the surface scan could not run (%s)" % watch.reason)
				break
			done = last + 1
			watch.reason = ""
		covered = done * 100 / blocks if blocks else 0
		part.details.append("- Surface scan: %.0f%% of the disk read, %d unreadable blocks of 4 KiB%s" % (
			covered, bad, "" if done >= blocks else " (stopped: %s)" % watch.reason))
		if bad:
			part.add(REPLACE, "%d unreadable blocks: copy the data off and replace the disk" % bad)
		elif done >= blocks:
			part.add(GOOD, "every block of the disk could be read")
		if not watch.reason:
			watch.reason = "finished"
	if watch.reason.startswith("temperature"):
		part.add(WATCH, "it reached %.0f C and was stopped: the disk gets too hot under load" % watch.peak)
	if watch.reason.startswith("stopped"):
		part.add(UNKNOWN, "stopped early by the person")
	if not part.findings:
		part.add(GOOD, "read at normal speed without errors" + ("" if args.surface else "; no surface scan (add --surface)"))
	part.details.append("- Temperature: %s (limit %.0f C)" % (watch.peak_text(), watch.max_temp))
	part.details.append("- Read-only: fio --readonly and badblocks without -w or -n; nothing was written to the disk.")
	return part, "; ".join(commands)


def cmd_stress(args):
	work = args.work
	runners = {"cpu": stress_cpu, "memory": stress_memory, "gpu": stress_gpu, "disk": stress_disk}
	result = runners[args.part](args, work)
	if result is None:
		return 3
	part, command = result
	print("Command: `%s`" % command)
	print()
	print(verdict_report([part]))
	return 0


# --- Command line -------------------------------------------------------------------------


def main(argv):
	parser = argparse.ArgumentParser(prog="workshop.py")
	sub = parser.add_subparsers(dest="cmd", required=True)
	p = sub.add_parser("health")
	p.add_argument("dir")
	p.add_argument("--smart-timeout", type=int, default=20)
	p = sub.add_parser("specs")
	p.add_argument("dir")
	p.add_argument("--expect")
	p = sub.add_parser("stress")
	p.add_argument("part", choices=["cpu", "memory", "gpu", "disk"])
	p.add_argument("disk", nargs="?")
	p.add_argument("--work", required=True)
	p.add_argument("--minutes", type=float, default=None)
	p.add_argument("--max-temp", type=float, default=None)
	p.add_argument("--megabytes", type=int, default=None)
	p.add_argument("--gpu")
	p.add_argument("--surface", action="store_true")
	p.add_argument("--allow-no-sensor", action="store_true")
	p = sub.add_parser("evtx")
	p.add_argument("file")
	p.add_argument("days", type=int, nargs="?", default=30)
	args = parser.parse_args(argv)
	if args.cmd == "health":
		return cmd_health(args)
	if args.cmd == "specs":
		return cmd_specs(args)
	if args.cmd == "evtx":
		print(json.dumps(evtx_summary(args.file, args.days)))
		return 0
	if args.minutes is None:
		args.minutes = {"cpu": 10, "memory": 30, "gpu": 10, "disk": 60}[args.part]
	if args.minutes <= 0 or args.minutes > 24 * 60:
		parser.error("--minutes must be between 0 and 1440")
	return cmd_stress(args)


if __name__ == "__main__":
	sys.exit(main(sys.argv[1:]))
