cmake_minimum_required(VERSION 3.16)
project(crash_reporter_tools CXX C)

set(CMAKE_CXX_STANDARD 17)
set(CMAKE_CXX_STANDARD_REQUIRED ON)

set(BP ${CMAKE_SOURCE_DIR}/thirdparty/breakpad)
set(BP_SRC ${BP}/src)

file(GLOB PROCESSOR_CC CONFIGURE_DEPENDS ${BP_SRC}/processor/*.cc)
list(FILTER PROCESSOR_CC EXCLUDE REGEX "unittest|selftest|minidump_stackwalk|minidump_dump|microdump_stackwalk|synth_minidump")
if(WIN32)
  list(FILTER PROCESSOR_CC EXCLUDE REGEX "path_helper")
endif()

file(GLOB LIBDISASM_C CONFIGURE_DEPENDS ${BP_SRC}/third_party/libdisasm/*.c)

set(COMMON_CC
  ${BP_SRC}/common/convert_UTF.cc
  ${BP_SRC}/common/md5.cc
  ${BP_SRC}/common/string_conversion.cc
)
if(NOT WIN32)
  list(APPEND COMMON_CC ${BP_SRC}/common/path_helper.cc)
endif()

add_executable(minidump_reader
  cmd/minidump_reader/main.cpp
  ${PROCESSOR_CC}
  ${COMMON_CC}
  ${LIBDISASM_C}
)
target_include_directories(minidump_reader PRIVATE
  ${BP_SRC}
  ${BP_SRC}/third_party/libdisasm
)
if(WIN32)
  target_include_directories(minidump_reader PRIVATE ${BP}/compat)
endif()
target_compile_definitions(minidump_reader PRIVATE NOMINMAX)
if(UNIX)
  target_link_libraries(minidump_reader PRIVATE pthread)
endif()
if(MSVC)
  target_compile_options(minidump_reader PRIVATE /W3 /wd4244 /wd4267 /wd4996 /wd4018 /EHsc)
  target_compile_definitions(minidump_reader PRIVATE _CRT_SECURE_NO_WARNINGS)
endif()

if(WIN32)
  add_executable(dump_syms
    ${BP_SRC}/tools/windows/dump_syms/dump_syms.cc
    ${BP_SRC}/common/windows/pdb_source_line_writer.cc
    ${BP_SRC}/common/windows/pe_source_line_writer.cc
    ${BP_SRC}/common/windows/omap.cc
    ${BP_SRC}/common/windows/dia_util.cc
    ${BP_SRC}/common/windows/pe_util.cc
    ${BP_SRC}/common/windows/guid_string.cc
    ${BP_SRC}/common/windows/string_utils.cc
  )
  target_include_directories(dump_syms PRIVATE ${BP_SRC})
  target_compile_definitions(dump_syms PRIVATE NOMINMAX _CRT_SECURE_NO_WARNINGS UNICODE _UNICODE)

  set(_dia_roots
    "$ENV{VSINSTALLDIR}/DIA SDK"
    "C:/Program Files/Microsoft Visual Studio/18/Community/DIA SDK"
    "C:/Program Files/Microsoft Visual Studio/18/Professional/DIA SDK"
    "C:/Program Files/Microsoft Visual Studio/18/Enterprise/DIA SDK"
    "C:/Program Files/Microsoft Visual Studio/2022/Community/DIA SDK"
    "C:/Program Files/Microsoft Visual Studio/2022/Professional/DIA SDK"
    "C:/Program Files/Microsoft Visual Studio/2022/Enterprise/DIA SDK"
    "C:/Program Files/Microsoft Visual Studio/2022/BuildTools/DIA SDK"
    "C:/Program Files (x86)/Microsoft Visual Studio/2022/BuildTools/DIA SDK"
  )
  find_path(DIA_INCLUDE_DIR dia2.h PATHS ${_dia_roots} PATH_SUFFIXES include)
  if(CMAKE_SIZEOF_VOID_P EQUAL 8)
    set(_dia_lib_suffix lib/amd64)
  else()
    set(_dia_lib_suffix lib)
  endif()
  find_library(DIA_GUIDS_LIB diaguids PATHS ${_dia_roots} PATH_SUFFIXES ${_dia_lib_suffix})
  if(NOT DIA_INCLUDE_DIR OR NOT DIA_GUIDS_LIB)
    message(FATAL_ERROR "DIA SDK not found (need dia2.h and diaguids.lib). Install Visual Studio C++ workload.")
  endif()
  target_include_directories(dump_syms PRIVATE ${DIA_INCLUDE_DIR})
  target_link_libraries(dump_syms PRIVATE ${DIA_GUIDS_LIB} imagehlp ole32 oleaut32)
  if(MSVC)
    target_compile_options(dump_syms PRIVATE /W3 /wd4244 /wd4267 /wd4996 /EHsc)
  endif()
endif()
