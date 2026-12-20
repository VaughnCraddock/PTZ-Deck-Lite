#include <windows.h>
#include <winrt/Windows.ApplicationModel.h>
#include <winrt/Windows.Foundation.h>
#include <filesystem>
#include <string>

// The manifest launches this executable without arguments at sign-in.
// The desktop app invokes it with an operation to manage that same task.
int WINAPI wWinMain(HINSTANCE, HINSTANCE, PWSTR arguments, int) {
    std::wstring op(arguments);
    try {
        if (op.empty()) {
            wchar_t path[32768]{};
            if (!GetModuleFileNameW(nullptr, path, ARRAYSIZE(path))) return 10;
            auto app = std::filesystem::path(path).parent_path() / L"PTZ-Deck-Lite.exe";
            std::wstring command = L"\"" + app.wstring() + L"\" --minimized";
            STARTUPINFOW startup{sizeof(startup)};
            PROCESS_INFORMATION process{};
            if (!CreateProcessW(app.c_str(), command.data(), nullptr, nullptr, FALSE, 0,
                                nullptr, nullptr, &startup, &process)) return 10;
            CloseHandle(process.hThread);
            CloseHandle(process.hProcess);
            return 0;
        }
        using namespace winrt::Windows::ApplicationModel;
        winrt::init_apartment();
        auto task = StartupTask::GetAsync(L"PTZDeckSignIn").get();
        if (op == L"disable") task.Disable();
        auto state = op == L"enable" ? task.RequestEnableAsync().get() : task.State();
        bool enabled = state == StartupTaskState::Enabled || state == StartupTaskState::EnabledByPolicy;
        if (op == L"disable") return enabled ? 3 : 0;
        if (enabled) return 0;
        if (state == StartupTaskState::DisabledByUser || state == StartupTaskState::DisabledByPolicy) return 3;
        return 2;
    } catch (...) {
        return 10;
    }
}
