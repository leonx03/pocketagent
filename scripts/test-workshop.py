#!/usr/bin/env python3
"""Tests for the hardware workshop (live/config/includes.chroot/usr/local/lib/pocketagent/workshop.py).

    python3 -I scripts/test-workshop.py     (scripts/lint.sh runs it)

Each test builds a fake /sys and /proc, and the folder pa-workshop fills with command
output, then checks the verdicts. Nothing here touches real hardware. The fixtures hold
made-up models and serials, no data of real machines.
"""

import importlib.util
import json
import os
import re
import shutil
import sys
import tempfile
import time
import unittest

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
INC = os.path.join(ROOT, "live/config/includes.chroot")
MODULE = os.path.join(INC, "usr/local/lib/pocketagent/workshop.py")
SCRIPT = os.path.join(INC, "usr/local/sbin/pa-workshop")

FAKE = tempfile.mkdtemp(prefix="pa-workshop-test.")
os.environ["PA_SYS"] = os.path.join(FAKE, "sys")
os.environ["PA_PROC"] = os.path.join(FAKE, "proc")
sys.dont_write_bytecode = True  # no __pycache__ next to a file that ships in the image
spec = importlib.util.spec_from_file_location("workshop", MODULE)
ws = importlib.util.module_from_spec(spec)
spec.loader.exec_module(ws)


def put(path, text):
	path = os.path.join(FAKE, path)
	os.makedirs(os.path.dirname(path), exist_ok=True)
	with open(path, "w", encoding="utf-8") as f:
		f.write(text)
	return path


def smart(**extra):
	data = {"smartctl": {"exit_status": 0}, "smart_status": {"passed": True}, "model_name": "Example SSD 1TB",
		"serial_number": "TEST0001", "power_on_time": {"hours": 1200}}
	data.update(extra)
	return data


class Base(unittest.TestCase):
	def setUp(self):
		for d in ("sys", "proc", "tmp"):
			shutil.rmtree(os.path.join(FAKE, d), ignore_errors=True)
		self.tmp = os.path.join(FAKE, "tmp")
		os.makedirs(self.tmp)

	def part(self):
		return ws.Part("Disk")


class DiskVerdicts(Base):
	def test_healthy_nvme(self):
		p = self.part()
		ws.disk_verdict(p, smart(nvme_smart_health_information_log={"percentage_used": 3, "media_errors": 0, "critical_warning": 0}), "0", 20)
		self.assertEqual(p.verdict, ws.GOOD)

	def test_worn_nvme_is_watched(self):
		p = self.part()
		ws.disk_verdict(p, smart(nvme_smart_health_information_log={"percentage_used": 85}), "0", 20)
		self.assertEqual(p.verdict, ws.WATCH)

	def test_nvme_read_only_is_replaced(self):
		p = self.part()
		ws.disk_verdict(p, smart(nvme_smart_health_information_log={"critical_warning": 0x08}), "0", 20)
		self.assertEqual(p.verdict, ws.REPLACE)
		self.assertIn("read-only", p.reason())

	def test_pending_sectors_are_replaced(self):
		p = self.part()
		table = [{"id": 197, "raw": {"value": 8}}, {"id": 5, "raw": {"value": 0}}]
		ws.disk_verdict(p, smart(ata_smart_attributes={"table": table}), "0", 20)
		self.assertEqual(p.verdict, ws.REPLACE)

	def test_crc_errors_point_at_the_cable(self):
		p = self.part()
		ws.disk_verdict(p, smart(ata_smart_attributes={"table": [{"id": 199, "raw": {"value": 12}}]}), "0", 20)
		self.assertEqual(p.verdict, ws.WATCH)
		self.assertIn("cable", p.reason())

	def test_no_answer_is_replaced(self):
		p = self.part()
		ws.disk_verdict(p, None, "124", 20)
		self.assertEqual(p.verdict, ws.REPLACE)

	def test_failed_smart(self):
		p = self.part()
		ws.disk_verdict(p, smart(smart_status={"passed": False}), "0", 20)
		self.assertEqual(p.verdict, ws.REPLACE)

	def test_unreadable_is_not_checked(self):
		p = self.part()
		ws.disk_verdict(p, None, "2", 20)
		self.assertEqual(p.verdict, ws.UNKNOWN)


class OtherParts(Base):
	def test_memory_without_edac(self):
		self.assertEqual(ws.memory_part({}).verdict, ws.UNKNOWN)

	def test_memory_with_corrected_errors(self):
		put("sys/devices/system/edac/mc/mc0/ce_count", "3\n")
		put("sys/devices/system/edac/mc/mc0/ue_count", "0\n")
		self.assertEqual(ws.memory_part({}).verdict, ws.WATCH)

	def test_memory_with_uncorrected_errors(self):
		put("sys/devices/system/edac/mc/mc0/ce_count", "0\n")
		put("sys/devices/system/edac/mc/mc0/ue_count", "1\n")
		self.assertEqual(ws.memory_part({}).verdict, ws.REPLACE)

	def cpu_temp(self, celsius):
		put("sys/class/hwmon/hwmon0/name", "coretemp\n")
		put("sys/class/hwmon/hwmon0/temp1_label", "Package id 0\n")
		put("sys/class/hwmon/hwmon0/temp1_input", "%d\n" % (celsius * 1000))
		put("sys/class/hwmon/hwmon0/temp1_crit", "100000\n")

	def test_cool_cpu(self):
		self.cpu_temp(42)
		self.assertEqual(ws.cooling_part().verdict, ws.GOOD)

	def test_hot_cpu_at_rest(self):
		self.cpu_temp(88)
		p = ws.cooling_part()
		self.assertEqual(p.verdict, ws.REPLACE)
		self.assertIn("cooler", p.reason())

	def battery(self, full, design):
		put("sys/class/power_supply/BAT0/uevent", "POWER_SUPPLY_TYPE=Battery\nPOWER_SUPPLY_STATUS=Discharging\n"
			"POWER_SUPPLY_ENERGY_FULL=%d\nPOWER_SUPPLY_ENERGY_FULL_DESIGN=%d\nPOWER_SUPPLY_CYCLE_COUNT=300\n" % (full, design))

	def test_worn_battery(self):
		self.battery(25000000, 50000000)
		self.assertEqual(ws.battery_part().verdict, ws.REPLACE)

	def test_battery_to_watch(self):
		self.battery(38000000, 50000000)
		self.assertEqual(ws.battery_part().verdict, ws.WATCH)

	def test_no_battery(self):
		self.assertEqual(ws.battery_part().verdict, ws.UNKNOWN)

	def test_firmware_update_available(self):
		put("tmp/fwupd.rc", "0\n")
		put("tmp/fwupd.json", json.dumps({"Devices": [{"Name": "System Firmware", "Version": "1.2", "Releases": [{"Version": "1.5", "Summary": "BIOS"}]}]}))
		p = ws.firmware_part(self.tmp)
		self.assertEqual(p.verdict, ws.WATCH)
		self.assertTrue(any("1.2 -> 1.5" in d for d in p.details))

	def test_firmware_up_to_date(self):
		put("tmp/fwupd.rc", "2\n")
		put("tmp/fwupd.json.err", "No updates available\n")
		self.assertEqual(ws.firmware_part(self.tmp).verdict, ws.GOOD)

	def test_firmware_offline(self):
		put("tmp/fwupd.rc", "skipped\n")
		self.assertEqual(ws.firmware_part(self.tmp).verdict, ws.UNKNOWN)

	def test_kernel_log(self):
		log = ("2026-12-18T10:00:00 host kernel: I/O error, dev sda, sector 1234 op 0x0:(READ)\n"
			"2026-12-18T10:00:01 host kernel: mce: [Hardware Error]: Machine check events logged\n"
			"2026-12-18T10:00:02 host kernel: usb 1-1: new high-speed USB device\n")
		counts, samples, disks = ws.kernel_summary(log)
		self.assertEqual(counts, {"disk": 1, "memory": 1})
		self.assertEqual(disks, {"sda": 1})
		self.assertEqual(ws.kernel_part(counts, samples).verdict, ws.WATCH)

	def test_windows_log(self):
		events = [{"category": "disk", "provider": "disk", "id": 7, "count": 12, "last": "2026-12-01"},
			{"category": "unexpected shutdown", "provider": "Kernel-Power", "id": 41, "count": 1, "last": "2026-11-20"}]
		put("tmp/windows/nvme0n1p3.json", json.dumps({"days": 30, "events": events}))
		p = ws.windows_part(self.tmp)
		self.assertEqual(p.verdict, ws.REPLACE)

	def test_windows_log_unreadable(self):
		put("tmp/windows/sda2.json", "")
		put("tmp/windows/sda2.err", "no answer within 240 s\n")
		self.assertEqual(ws.windows_part(self.tmp).verdict, ws.UNKNOWN)

	def test_whole_health_report(self):
		put("tmp/guard.txt", "/dev/sda the stick\n/dev/nvme0n1 read-only\n")
		put("tmp/smart/sda.rc", "stick\n")
		put("tmp/smart/nvme0n1.rc", "0\n")
		put("tmp/smart/nvme0n1.json", json.dumps(smart(nvme_smart_health_information_log={"percentage_used": 1})))
		put("tmp/kernel.log", "")
		put("tmp/fwupd.rc", "skipped\n")
		report = ws.verdict_report(ws.health(self.tmp, 20))
		self.assertIn("| Disk /dev/nvme0n1, Example SSD 1TB", report)
		self.assertNotIn("/dev/sda", report)  # the stick is never judged
		self.assertIn("### Battery: Not checked", report)


class Specs(Base):
	def pci(self, slot, cls, cur, curw, top, topw, parent=None):
		base = "sys/devices/pci0000:00/" + (parent + "/" if parent else "") + slot
		put(base + "/class", cls + "\n")
		put(base + "/current_link_speed", cur + "\n")
		put(base + "/current_link_width", "%d\n" % curw)
		put(base + "/max_link_speed", top + "\n")
		put(base + "/max_link_width", "%d\n" % topw)
		os.makedirs(os.path.join(FAKE, "sys/bus/pci/devices"), exist_ok=True)
		link = os.path.join(FAKE, "sys/bus/pci/devices", slot)
		if not os.path.islink(link):
			os.symlink(os.path.join(FAKE, base), link)

	def test_narrow_and_slow_links(self):
		self.pci("0000:00:01.0", "0x060400", "16.0 GT/s PCIe", 16, "16.0 GT/s PCIe", 16)
		self.pci("0000:01:00.0", "0x030000", "2.5 GT/s PCIe", 4, "16.0 GT/s PCIe", 16, parent="0000:00:01.0")
		self.pci("0000:02:00.0", "0x010802", "8.0 GT/s PCIe", 4, "16.0 GT/s PCIe", 4)
		put("tmp/lspci.txt", "0000:01:00.0 VGA compatible controller: Example Graphics X1\n0000:02:00.0 Non-Volatile memory controller: Example NVMe\n")
		parts = {p.name: p for p in ws.specs(self.tmp, None)}
		pcie = parts["PCIe links"]
		self.assertEqual(pcie.verdict, ws.WATCH)
		reasons = pcie.reason()
		self.assertIn("4 of 16 lanes", reasons)  # the graphics card's narrow link
		self.assertIn("Example NVMe runs at Gen3", reasons)
		self.assertNotIn("Graphics X1 runs at Gen1", reasons)  # slowed at rest: not a fault

	def dmi(self, modules, slots):
		blocks = ["Handle 0x0010, DMI type 16, 23 bytes\nPhysical Memory Array\n\tUse: System Memory\n\tError Correction Type: None\n\tMaximum Capacity: 64 GB\n"]
		for i in range(slots):
			if i < len(modules):
				size, rated, running = modules[i]
				blocks.append("Handle 0x%04x, DMI type 17, 92 bytes\nMemory Device\n\tSize: %d GB\n\tLocator: DIMM %d\n\tType: DDR4\n"
					"\tSpeed: %d MT/s\n\tManufacturer: Example\n\tPart Number: EX-%d\n\tConfigured Memory Speed: %d MT/s\n" % (0x20 + i, size, i, rated, size, running))
			else:
				blocks.append("Handle 0x%04x, DMI type 17, 92 bytes\nMemory Device\n\tSize: No Module Installed\n\tLocator: DIMM %d\n" % (0x20 + i, i))
		put("tmp/dmi16.txt", blocks[0])
		put("tmp/dmi17.txt", "\n".join(blocks[1:]))

	def test_single_module(self):
		self.dmi([(8, 3200, 3200)], 2)
		put("proc/meminfo", "MemTotal:        8000000 kB\n")
		parts = {p.name: p for p in ws.specs(self.tmp, None)}
		self.assertEqual(parts["Memory"].verdict, ws.WATCH)
		self.assertIn("single channel", parts["Memory"].reason())

	def test_spec_sheet(self):
		self.dmi([(8, 3200, 2666), (8, 3200, 2666)], 2)
		put("proc/meminfo", "MemTotal:       16000000 kB\n")
		put("proc/cpuinfo", "processor\t: 0\nmodel name\t: Example(R) Core(TM) i5-1234 CPU\n")
		put("tmp/disks.txt", "/dev/nvme0n1 Example SSD 512GB 512 GB\n")
		expect = ws.read_expect(put("expect.txt", "cpu: i5-1234\nmemory_gb: 32\nmemory_speed: 2666\ndisk: 512\n"))
		parts = {p.name: p for p in ws.specs(self.tmp, expect)}
		sheet = parts["Spec sheet"]
		self.assertEqual(sheet.verdict, ws.WATCH)
		self.assertIn("Memory: the sheet says 32 GB, the machine has 16 GB", sheet.reason())
		self.assertNotIn("CPU", sheet.reason())
		self.assertNotIn("Disk", sheet.reason())
		self.assertEqual(parts["Memory"].verdict, ws.GOOD)  # slower than rated: noted, not a fault

	def test_template_without_sheet(self):
		parts = {p.name: p for p in ws.specs(self.tmp, None)}
		self.assertTrue(any("memory_gb:" in line for line in parts["Spec sheet"].details))


class Stress(Base):
	def test_memtester_output(self):
		text = "Loop 1/1:\n  Stuck Address       :   \b\b\bsetting   1\b\b\b\b\b\b\b\b\b\b\b           \b\b\b\b\b\b\b\b\b\b\bok\n  Random Value        : ok\n"
		clean = ws.undo_backspaces(text)
		self.assertEqual(re.findall(r"^\s+([A-Za-z][A-Za-z ]+?)\s*:\s*(ok|FAILURE.*)$", clean, re.M),
			[("Stuck Address", "ok"), ("Random Value", "ok")])

	def test_time_limit_stops_the_load(self):
		sensor = put("sys/class/hwmon/hwmon0/temp1_input", "50000\n")
		watch = ws.Watch([(sensor, "test", None)], 90, 2)
		start = time.monotonic()
		rc = watch.run(["sleep", "30"], os.path.join(self.tmp, "out"), "test")
		self.assertIsNone(rc)
		self.assertLess(time.monotonic() - start, 10)
		self.assertTrue(watch.reason.startswith("time limit"))

	def test_temperature_limit_stops_the_load(self):
		sensor = put("sys/class/hwmon/hwmon0/temp1_input", "95000\n")
		watch = ws.Watch([(sensor, "test", None)], 90, 60)
		start = time.monotonic()
		watch.run(["sleep", "30"], os.path.join(self.tmp, "out"), "test")
		self.assertLess(time.monotonic() - start, 10)
		self.assertTrue(watch.reason.startswith("temperature limit"))
		self.assertEqual(watch.peak, 95)

	def test_finished_load(self):
		watch = ws.Watch([], 90, 60)
		self.assertEqual(watch.run(["true"], os.path.join(self.tmp, "out"), "test"), 0)

	def test_disk_sensor_found_through_the_device(self):
		put("sys/devices/pci0000:00/0000:02:00.0/nvme/nvme0/x", "")
		os.makedirs(os.path.join(FAKE, "sys/block/nvme0n1"))
		os.symlink(os.path.join(FAKE, "sys/devices/pci0000:00/0000:02:00.0/nvme/nvme0"), os.path.join(FAKE, "sys/block/nvme0n1/device"))
		put("sys/class/hwmon/hwmon3/name", "nvme\n")
		put("sys/class/hwmon/hwmon3/temp1_label", "Composite\n")
		put("sys/class/hwmon/hwmon3/temp1_input", "41000\n")
		os.symlink(os.path.join(FAKE, "sys/devices/pci0000:00/0000:02:00.0/nvme/nvme0"), os.path.join(FAKE, "sys/class/hwmon/hwmon3/device"))
		sensors = ws.disk_sensors("nvme0n1")
		self.assertEqual(len(sensors), 1)
		self.assertEqual(ws.hottest(sensors), 41)


class ReadOnly(unittest.TestCase):
	"""The workshop never writes to a disk: guard against a later edit that would."""

	def source(self):
		with open(MODULE, encoding="utf-8") as f:
			module = f.read()
		with open(SCRIPT, encoding="utf-8") as f:
			script = f.read()
		return module + script

	def test_fio_is_read_only(self):
		text = self.source()
		self.assertIn('"fio", "--readonly"', text)
		self.assertNotRegex(text, r"--rw=(write|randwrite|rw|randrw|trim)")

	def test_badblocks_has_no_write_mode(self):
		for line in self.source().splitlines():
			if "badblocks" in line and "[" in line and '"-b"' in line:
				self.assertNotIn('"-w"', line)
				self.assertNotIn('"-n"', line)

	def test_no_smart_self_test_or_setting(self):
		found = re.findall(r"smartctl( --json)?( -[aHAx])* -[tsoS]\b", self.source())
		self.assertEqual(found, [], "smartctl with a self-test or a setting")

	def test_windows_is_mounted_read_only(self):
		with open(SCRIPT, encoding="utf-8") as f:
			mounts = [line for line in f if re.search(r"\bmount -t", line)]
		self.assertTrue(mounts)
		for line in mounts:
			self.assertIn("-o ro", line)


if __name__ == "__main__":
	try:
		unittest.main(verbosity=1)
	finally:
		shutil.rmtree(FAKE, ignore_errors=True)
