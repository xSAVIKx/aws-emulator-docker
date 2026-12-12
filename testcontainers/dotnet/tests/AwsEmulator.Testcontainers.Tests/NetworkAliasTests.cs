// Network alias: a second container on the same network calls https://aws:9297 and
// verifies the certificate with the emulator CA.
//
// Maintainer: Yurii Serhiichuk <yurii@serhiichuk.dev>
// SPDX-License-Identifier: Apache-2.0

using System.Text;
using DotNet.Testcontainers.Builders;

namespace AwsEmulator.Testcontainers.Tests;

public class NetworkAliasTests(EmulatorFixture aws)
{
    private const string CurlImage =
        "curlimages/curl:8.24.0@sha256:7e4453d5b75226300a567e6b7b865d8c0da503d1550bbf5cd57849d69c8d9d4c";

    [Fact]
    public async Task Alias_IsInCertificate()
    {
        var ct = TestContext.Current.CancellationToken;

        await using var curl = new ContainerBuilder(CurlImage)
            .WithNetwork(aws.Network)
            .WithResourceMapping(Encoding.UTF8.GetBytes(aws.Container.CaCertificatePem), FilePath.Of("/ca.pem"))
            .WithCommand("-sf", "--cacert", "/ca.pem", $"https://{EmulatorFixture.Alias}:{AwsEmulatorBuilder.EmulatorPort}/__admin/health")
            .Build();
        await curl.StartAsync(ct);

        var exitCode = await curl.GetExitCodeAsync(ct);
        var (stdout, stderr) = await curl.GetLogsAsync(timestampsEnabled: false, ct: ct);

        Assert.True(exitCode == 0, $"curl exit code {exitCode}: {stderr}");
        Assert.Equal("ok", stdout.Trim());
    }
}
