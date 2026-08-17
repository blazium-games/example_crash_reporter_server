// Windows-friendly Breakpad minidump stackwalk helper.
// Usage: minidump_reader [--symbols DIR] [--out FILE] <minidump.dmp>

#include <stdio.h>
#include <string.h>

#include <limits>
#include <string>
#include <vector>

#include "common/scoped_ptr.h"
#include "common/using_std_string.h"
#include "google_breakpad/processor/basic_source_line_resolver.h"
#include "google_breakpad/processor/minidump.h"
#include "google_breakpad/processor/minidump_processor.h"
#include "google_breakpad/processor/process_state.h"
#include "processor/simple_symbol_supplier.h"
#include "processor/stackwalk_common.h"

using google_breakpad::BasicSourceLineResolver;
using google_breakpad::Minidump;
using google_breakpad::MinidumpMemoryList;
using google_breakpad::MinidumpProcessor;
using google_breakpad::MinidumpThreadList;
using google_breakpad::ProcessState;
using google_breakpad::SimpleSymbolSupplier;
using google_breakpad::scoped_ptr;

static void usage(const char *argv0) {
	fprintf(stderr,
			"Usage: %s [--symbols DIR] [--out FILE] <minidump.dmp>\n",
			argv0);
}

int main(int argc, char **argv) {
	std::string symbols_dir;
	std::string out_path;
	std::string dump_path;
	for (int i = 1; i < argc; ++i) {
		if (strcmp(argv[i], "--symbols") == 0 && i + 1 < argc) {
			symbols_dir = argv[++i];
		} else if (strcmp(argv[i], "--out") == 0 && i + 1 < argc) {
			out_path = argv[++i];
		} else if (strcmp(argv[i], "-h") == 0 || strcmp(argv[i], "--help") == 0) {
			usage(argv[0]);
			return 0;
		} else if (argv[i][0] == '-') {
			usage(argv[0]);
			return 1;
		} else {
			dump_path = argv[i];
		}
	}
	if (dump_path.empty()) {
		usage(argv[0]);
		return 1;
	}

	if (!out_path.empty()) {
		if (!freopen(out_path.c_str(), "w", stdout)) {
			fprintf(stderr, "Unable to open --out file\n");
			return 1;
		}
	}

	scoped_ptr<SimpleSymbolSupplier> supplier;
	if (!symbols_dir.empty()) {
		std::vector<string> paths;
		paths.push_back(symbols_dir);
		supplier.reset(new SimpleSymbolSupplier(paths));
	}

	BasicSourceLineResolver resolver;
	MinidumpProcessor processor(supplier.get(), &resolver);
	MinidumpThreadList::set_max_threads(std::numeric_limits<uint32_t>::max());
	MinidumpMemoryList::set_max_regions(std::numeric_limits<uint32_t>::max());

	Minidump dump(dump_path);
	if (!dump.Read()) {
		fprintf(stderr, "Minidump could not be read: %s\n", dump_path.c_str());
		return 2;
	}
	ProcessState state;
	if (processor.Process(&dump, &state) != google_breakpad::PROCESS_OK) {
		fprintf(stderr, "MinidumpProcessor::Process failed\n");
		return 3;
	}
	PrintProcessState(state, false, &resolver);
	fflush(stdout);
	return 0;
}
